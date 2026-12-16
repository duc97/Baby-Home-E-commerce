package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/configclient"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/natsjs/natstest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
	configchangedv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/migrations"
)

// logBuf lets the test read the "listening" lines serve writes from other goroutines.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }

// addr returns where the named server of serve listens (the three listen on port 0, so the log is the only place that says).
func (l *logBuf) addr(name string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range strings.Split(l.b.String(), "\n") {
		var e struct{ Msg, Server, Addr string }
		if json.Unmarshal([]byte(line), &e) == nil && e.Msg == "listening" && e.Server == name {
			return e.Addr
		}
	}
	return ""
}

// eventually polls cond until it holds or the deadline passes.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !cond(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func setHeaders(h map[string]string) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			for k, v := range h {
				req.Header().Set(k, v)
			}
			return next(ctx, req)
		}
	})
}

// reason is the machine-readable refusal the gateway maps to its HTTP answer (handler.reasonHeader).
func reason(err error) string {
	var ce *connect.Error
	if errors.As(err, &ce) {
		return ce.Meta().Get("Error-Reason")
	}
	return ""
}

type fps struct{ FPS int }

// The whole chain on real parts: serve() as main runs it (real config loading, Postgres, relay to JetStream, the service-token and
// operator-token checks, the device listener) with the gateway's calls made the way the gateway makes them and a real configclient
// as the device. The gateway's REST layer is not in it: its packages are internal to services/gateway and these to services/config.
func TestAnOperatorsWriteReachesADeviceAndRevokingItStopsIt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	gwSeed, adminSeed := strings.Repeat("01", 32), strings.Repeat("02", 32)
	signer, err := authn.NewServiceSigner("gateway", gwSeed)
	if err != nil {
		t.Fatal(err)
	}
	gwPub, err := authn.PublicKeyHex(gwSeed)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := authn.NewAdminIssuer(adminSeed)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(issuer.JWKSHandler())
	defer jwks.Close()
	token := func(roles ...string) string {
		tok, _, err := issuer.IssueRoles(uuid.NewString(), uuid.NewString(), roles)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}

	callers := filepath.Join(t.TempDir(), "callers")
	if err := os.WriteFile(callers, []byte("gateway:"+gwPub+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	natsURL := natstest.Start(t)
	for k, v := range map[string]string{
		"ENV": "dev", "DATABASE_URL_FILE": pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "config", migrations.FS).Path(),
		"TRUSTED_CALLERS_FILE": callers, "USER_ADMIN_JWKS_URL": jwks.URL, "NATS_URL": natsURL, "DB_MAX_CONNS": "4",
		"HTTP_ADDR": "127.0.0.1:0", "DEVICE_ADDR": "127.0.0.1:0", "ADMIN_ADDR": "127.0.0.1:0",
	} {
		t.Setenv("CONFIG_"+k, v)
	}
	cfg, err := config.Load[Config](serviceName)
	if err != nil {
		t.Fatal(err)
	}

	logs := &logBuf{}
	var level slog.LevelVar
	served := make(chan error, 1)
	serveCtx, stop := context.WithCancel(ctx)
	go func() { served <- serve(serveCtx, slog.New(slog.NewJSONHandler(logs, nil)), &level, cfg) }()
	t.Cleanup(func() {
		stop()
		if err := <-served; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
	eventually(t, "the listeners", func() bool { return logs.addr("api") != "" && logs.addr("device") != "" && logs.addr("admin") != "" })
	apiURL, deviceURL := "http://"+logs.addr("api"), "http://"+logs.addr("device")

	// The gateway's side: its service token and the operator's token, as configsvc sends them.
	operator := func(tok string, signed bool) configv1connect.ConfigAdminServiceClient {
		opts := []connect.Interceptor{setHeaders(map[string]string{authn.StaffTokenHeader: tok})}
		if signed {
			opts = append(opts, signer.To("config"))
		}
		return configv1connect.NewConfigAdminServiceClient(http.DefaultClient, apiURL, connect.WithInterceptors(opts...))
	}
	admin := operator(token("ADMIN"), true)
	put := func(expected int64, schema int32, payload string) (int64, error) {
		r, err := admin.PutConfig(ctx, connect.NewRequest(&configv1.PutConfigRequest{ScopeId: "site-a", ExpectedVersion: expected, SchemaVersion: schema, Payload: []byte(payload)}))
		if err != nil {
			return 0, err
		}
		return r.Msg.GetVersion(), nil
	}

	// The checks in front of a write: no service token, a service token with a non-ADMIN operator.
	if _, err := operator(token("ADMIN"), false).GetScopeStatus(ctx, connect.NewRequest(&configv1.GetScopeStatusRequest{ScopeId: "site-a"})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("without the gateway's service token: %v", err)
	}
	if _, err := operator(token("CONTENT_EDITOR"), true).GetScopeStatus(ctx, connect.NewRequest(&configv1.GetScopeStatusRequest{ScopeId: "site-a"})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("an operator without ADMIN: %v", err)
	}

	if v, err := put(0, 1, `{"FPS":15}`); err != nil || v != 1 {
		t.Fatalf("first write: %d %v", v, err)
	}
	if _, err := put(0, 1, `{"FPS":99}`); reason(err) != "VERSION_CONFLICT" {
		t.Fatalf("a stale write: %v", err)
	}

	register := func(scope, device string) (string, error) {
		r, err := admin.RegisterDevice(ctx, connect.NewRequest(&configv1.RegisterDeviceRequest{ScopeId: scope, DeviceId: device}))
		if err != nil {
			return "", err
		}
		return r.Msg.GetToken(), nil
	}
	tok, err := register("site-a", "cam-1")
	if err != nil || tok == "" {
		t.Fatalf("register: %q %v", tok, err)
	}
	if _, err := register("site-a", "cam-1"); reason(err) != "DEVICE_EXISTS" {
		t.Errorf("registering the same device twice: %v", err)
	}
	other, err := register("site-b", "cam-9")
	if err != nil {
		t.Fatal(err)
	}

	// The device: a real client, through a proxy that counts what reaches the device listener.
	var calls atomic.Int64
	target, _ := url.Parse(deviceURL)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		httputil.NewSingleHostReverseProxy(target).ServeHTTP(w, r)
	}))
	defer proxy.Close()
	client, err := configclient.New(configclient.Options[fps]{
		BaseURL: proxy.URL, DeviceID: "cam-1", Token: func() string { return tok }, Dir: t.TempDir(), ScopeID: "site-a", SchemaMax: 1,
		Interval: 100 * time.Millisecond, Timeout: 5 * time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Validate: func(_ int32, p []byte) (fps, error) { var v fps; return v, json.Unmarshal(p, &v) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if s := client.Current(); s == nil || s.Version != 1 || s.Value.FPS != 15 {
		t.Fatalf("after boot: %+v", s)
	}
	eventually(t, "the device's report in the scope status", func() bool {
		r, err := admin.GetScopeStatus(ctx, connect.NewRequest(&configv1.GetScopeStatusRequest{ScopeId: "site-a"}))
		if err != nil {
			return false
		}
		d := r.Msg.GetDevices()
		return r.Msg.GetHeadVersion() == 1 && len(d) == 1 && d[0].GetDeviceId() == "cam-1" && d[0].GetVersion() == 1 &&
			d[0].GetSchemaMax() == 1 && d[0].GetStatus() == configv1.AppliedStatus_APPLIED_STATUS_APPLIED
	})

	// This build knows schema 1 only, so schema 2 is refused as unknown before the devices' schema_max is asked: SCHEMA_TOO_NEW
	// cannot be reached through the service until a second validator exists (the repository test covers that rule).
	if _, err := put(1, 2, `{"FPS":1}`); connect.CodeOf(err) != connect.CodeInvalidArgument || reason(err) != "" {
		t.Errorf("a schema this build does not know: %v", err)
	}
	if v, err := put(1, 1, `{"FPS":30}`); err != nil || v != 2 {
		t.Fatalf("second write: %d %v", v, err)
	}
	eventually(t, "the device to apply version 2", func() bool { s := client.Current(); return s.Version == 2 && s.Value.FPS == 30 })

	// The bus carries the two writes, the version only, and nothing for the refused ones.
	js, closeNATS, err := natsjs.Connect(natsURL, "e2e", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer closeNATS()
	var cons jetstream.Consumer
	eventually(t, "the CONFIG stream", func() bool {
		cons, err = js.OrderedConsumer(ctx, "CONFIG", jetstream.OrderedConsumerConfig{FilterSubjects: []string{"config.changed"}})
		return err == nil
	})
	for want := int64(1); want <= 2; want++ {
		msg, err := cons.Next(jetstream.FetchMaxWait(20 * time.Second))
		if err != nil {
			t.Fatal(err)
		}
		var ev configchangedv1.ConfigChanged
		if err := proto.Unmarshal(msg.Data(), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.EventId, ev.OccurredAt = "", nil; !proto.Equal(&ev, &configchangedv1.ConfigChanged{ScopeId: "site-a", Version: want, SchemaVersion: 1}) || len(ev.ProtoReflect().GetUnknown()) != 0 || bytes.Contains(msg.Data(), []byte("FPS")) {
			t.Errorf("event %d: %v", want, &ev)
		}
	}
	if msg, err := cons.Next(jetstream.FetchMaxWait(500 * time.Millisecond)); err == nil {
		t.Errorf("a third event nobody wrote: %q", msg.Data())
	}

	// Another scope's device is told nothing about site-a.
	device := func(id, tok string) configv1connect.ConfigDeviceServiceClient {
		return configv1connect.NewConfigDeviceServiceClient(http.DefaultClient, deviceURL, connect.WithInterceptors(setHeaders(map[string]string{"X-Device-Id": id, "Authorization": "Bearer " + tok})))
	}
	if _, err := device("cam-9", other).GetConfig(ctx, connect.NewRequest(&configv1.GetConfigRequest{ScopeId: "site-a", Version: 1})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("another scope's device reading site-a: %v", err)
	}

	// Revoked: the running config stays, and the client backs off instead of hammering the listener.
	if _, err := admin.RevokeDevice(ctx, connect.NewRequest(&configv1.RevokeDeviceRequest{DeviceId: "cam-1"})); err != nil {
		t.Fatal(err)
	}
	if _, err := device("cam-1", tok).GetHead(ctx, connect.NewRequest(&configv1.GetHeadRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a revoked device: %v", err)
	}
	before := calls.Load()
	<-time.After(1500 * time.Millisecond) // a window to count in; at a 100 ms interval a hot loop makes about 15 calls, the real backoff 3 to 5
	if n := calls.Load() - before; n > 5 || n == 0 {
		t.Errorf("%d calls in 1.5 s from a revoked device: no backoff, or it stopped polling", n)
	}
	if s := client.Current(); s.Version != 2 || s.Value.FPS != 30 {
		t.Errorf("the revoked device stopped serving its last-good config: %+v", s)
	}

	// A backend service reading its own tunables (wave 1): a device of the scope svc-x, through the same listener.
	svcPut := func(expected int64, payload string) error {
		_, err := admin.PutConfig(ctx, connect.NewRequest(&configv1.PutConfigRequest{ScopeId: "svc-x", ExpectedVersion: expected, SchemaVersion: 1, Payload: []byte(payload)}))
		return err
	}
	if err := svcPut(0, `{}`); err != nil {
		t.Fatal(err)
	}
	svcTok, err := register("svc-x", "svc-x")
	if err != nil {
		t.Fatal(err)
	}
	tokPath := filepath.Join(t.TempDir(), "config_token")
	if err := os.WriteFile(tokPath, []byte(svcTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var tokFile config.SecretFile
	if err := tokFile.UnmarshalText([]byte(tokPath)); err != nil {
		t.Fatal(err)
	}
	src, err := dynconfig.New(dynconfig.Options[svcTun]{
		Service: "x", URL: deviceURL, TokenFile: tokFile, Dir: t.TempDir(), Defaults: svcTun{Burst: 10},
		Validate: func(v svcTun) error {
			if v.Burst < 1 || v.Burst > 100 {
				return errors.New("burst out of bounds")
			}
			return nil
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Interval: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svcPut(1, `{"burst": 25}`); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the service follows its scope", func() bool { return src.Get().Burst == 25 })
	if err := svcPut(2, `{"burst": 5000}`); err != nil { // the config service accepts any object; the service's own bounds refuse it
		t.Fatal(err)
	}
	<-time.After(500 * time.Millisecond)
	if got := src.Get().Burst; got != 25 {
		t.Errorf("an out-of-bounds version replaced the running one: %d", got)
	}
	st, err := admin.GetScopeStatus(ctx, connect.NewRequest(&configv1.GetScopeStatusRequest{ScopeId: "svc-x"}))
	if err != nil || len(st.Msg.GetDevices()) != 1 || st.Msg.GetDevices()[0].GetStatus() != configv1.AppliedStatus_APPLIED_STATUS_REJECTED {
		t.Errorf("the refusal must show in the scope's status: %v %+v", err, st.Msg.GetDevices())
	}
}

type svcTun struct {
	Burst int `json:"burst"`
}
