package configclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
)

const token = "s3cret-token-value"

type cfg struct {
	FPS   int    `json:"fps"`
	Model string `json:"model"`
}

var validations atomic.Int32

func validate(_ int32, payload []byte) (*cfg, error) {
	validations.Add(1)
	var c cfg
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, err
	}
	if c.FPS <= 0 {
		return nil, errors.New("fps must be positive")
	}
	return &c, nil
}

// fake is config's device side: one scope, one head, credentials checked like the real interceptor.
type fake struct {
	configv1connect.UnimplementedConfigDeviceServiceHandler
	mu                       sync.Mutex
	head                     int64
	schema                   int32
	payload                  string
	wantToken                string
	reportErr                error
	answer                   func() *configv1.GetConfigResponse // overrides GetConfig's answer
	hang, hangReport         chan struct{}                      // block GetHead / ReportApplied until closed
	headCalls, getConfigHits int
	reportCalls              int
	reports                  []*configv1.ReportAppliedRequest
}

func (f *fake) set(head int64, schema int32, payload string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.head, f.schema, f.payload = head, schema, payload
}

func (f *fake) auth(h http.Header) error {
	if h.Get("X-Device-Id") != "dev-1" || h.Get("Authorization") != "Bearer "+f.wantToken {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	}
	return nil
}

func hold(ctx context.Context, release chan struct{}) error {
	if release == nil {
		return nil
	}
	select {
	case <-release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fake) GetHead(ctx context.Context, r *connect.Request[configv1.GetHeadRequest]) (*connect.Response[configv1.GetHeadResponse], error) {
	f.mu.Lock()
	f.headCalls++
	release := f.hang
	f.mu.Unlock()
	if err := hold(ctx, release); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.auth(r.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&configv1.GetHeadResponse{Version: f.head, SchemaVersion: f.schema}), nil
}

func (f *fake) GetConfig(_ context.Context, r *connect.Request[configv1.GetConfigRequest]) (*connect.Response[configv1.GetConfigResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getConfigHits++
	if err := f.auth(r.Header()); err != nil {
		return nil, err
	}
	if f.answer != nil {
		return connect.NewResponse(f.answer()), nil
	}
	if r.Msg.GetVersion() != f.head {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such version"))
	}
	return connect.NewResponse(&configv1.GetConfigResponse{Config: &configv1.Config{ScopeId: "site-a", Version: f.head, SchemaVersion: f.schema, Payload: []byte(f.payload)}}), nil
}

func (f *fake) ReportApplied(ctx context.Context, r *connect.Request[configv1.ReportAppliedRequest]) (*connect.Response[configv1.ReportAppliedResponse], error) {
	f.mu.Lock()
	f.reportCalls++
	release := f.hangReport
	f.mu.Unlock()
	if err := hold(ctx, release); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.auth(r.Header()); err != nil {
		return nil, err
	}
	if f.reportErr != nil {
		return nil, f.reportErr
	}
	f.reports = append(f.reports, r.Msg)
	return connect.NewResponse(&configv1.ReportAppliedResponse{}), nil
}

func (f *fake) calls() (head, get int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.headCalls, f.getConfigHits
}

func (f *fake) reported(version int64, st configv1.AppliedStatus) *configv1.ReportAppliedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reports {
		if r.GetVersion() == version && r.GetStatus() == st {
			return r
		}
	}
	return nil
}

type logs struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *logs) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func seal(e envelope) envelope { e.Sum = checksum(e); return e }

func put(t *testing.T, dir, name string, e envelope) {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(dir, name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }

func newFake() *fake {
	return &fake{head: 3, schema: 1, payload: `{"fps":15,"model":"a"}`, wantToken: token}
}

func serve(t *testing.T, f *fake) string {
	t.Helper()
	_, h := configv1connect.NewConfigDeviceServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle("/", h)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL
}

func deadURL(t *testing.T) string {
	t.Helper()
	s := httptest.NewServer(http.NotFoundHandler())
	u := s.URL
	s.Close()
	return u
}

func newClient(t *testing.T, url, dir string, mut func(*Options[*cfg])) (*Client[*cfg], *logs) {
	t.Helper()
	l := &logs{}
	o := Options[*cfg]{
		BaseURL: url, DeviceID: "dev-1", Token: func() string { return token }, Dir: dir, SchemaMax: 1,
		Validate: validate, Interval: 10 * time.Millisecond, Logger: slog.New(slog.NewTextHandler(l, nil)),
	}
	if mut != nil {
		mut(&o)
	}
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return c, l
}

func start(t *testing.T, c *Client[*cfg]) {
	t.Helper()
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func version(c *Client[*cfg]) int64 {
	if s := c.Current(); s != nil {
		return s.Version
	}
	return 0
}

func TestBootFetchesAppliesReportsAndSavesPrivately(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	c, _ := newClient(t, serve(t, f), dir, nil)
	start(t, c)

	if s := c.Current(); s == nil || s.Version != 3 || s.Value.FPS != 15 {
		t.Fatalf("current = %+v", s)
	}
	if r := f.reported(3, configv1.AppliedStatus_APPLIED_STATUS_APPLIED); r == nil || r.GetSchemaMax() != 1 {
		t.Fatalf("report = %+v", r)
	}
	st, err := os.Stat(filepath.Join(dir, lastGoodFile))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("last-good: %v %v", st, err)
	}
}

func TestBootOffline(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	first, _ := newClient(t, serve(t, f), dir, nil)
	start(t, first)
	first.Close()

	t.Run("from last-good", func(t *testing.T) {
		c, _ := newClient(t, deadURL(t), dir, nil)
		start(t, c)
		if version(c) != 3 {
			t.Fatalf("current = %+v", c.Current())
		}
	})
	t.Run("nothing on disk is an error", func(t *testing.T) {
		c, _ := newClient(t, deadURL(t), t.TempDir(), nil)
		if err := c.Start(context.Background()); err == nil || c.Current() != nil {
			t.Fatalf("err = %v, current = %+v", err, c.Current())
		}
	})
	t.Run("a rejected first config is an error", func(t *testing.T) {
		bad := newFake()
		bad.set(1, 1, `{"fps":0}`)
		c, _ := newClient(t, serve(t, bad), t.TempDir(), nil)
		if err := c.Start(context.Background()); err == nil {
			t.Fatal("started with no usable config")
		}
	})
}

func TestTornOrUnverifiedLastGoodIsIgnored(t *testing.T) {
	payload := []byte(`{"fps":15}`)
	good, _ := json.Marshal(seal(envelope{Version: 3, Schema: 1, Payload: payload}))
	wrongSum, _ := json.Marshal(envelope{Version: 3, Schema: 1, Sum: "00", Payload: payload})
	for name, content := range map[string][]byte{
		"cut in half": good[:len(good)/2], "garbage": []byte("not json"), "wrong checksum": wrongSum, "empty": nil,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, lastGoodFile), content, 0o600); err != nil {
				t.Fatal(err)
			}
			c, _ := newClient(t, deadURL(t), dir, nil)
			if err := c.Start(context.Background()); err == nil || c.Current() != nil {
				t.Fatalf("a bad file was used: err = %v, current = %+v", err, c.Current())
			}
		})
	}
}

func TestPollAppliesAnyChangedHeadEvenALowerOne(t *testing.T) {
	f := newFake()
	c, _ := newClient(t, serve(t, f), t.TempDir(), nil)
	start(t, c)

	for _, v := range []int64{7, 2} { // 2: a restored database
		f.set(v, 1, `{"fps":20}`)
		eventually(t, "the new head", func() bool { return version(c) == v })
	}
}

func TestAnUnchangedHeadFetchesNothingMore(t *testing.T) {
	f := newFake()
	c, _ := newClient(t, serve(t, f), t.TempDir(), nil)
	start(t, c)
	eventually(t, "several polls", func() bool { h, _ := f.calls(); return h >= 5 })
	if _, get := f.calls(); get != 1 {
		t.Fatalf("GetConfig calls = %d, want 1", get)
	}
}

func TestRejectedKeepsTheOldConfigReportsWhyAndIsNotRefetched(t *testing.T) {
	for name, tc := range map[string]struct {
		schema  int32
		payload string
		reason  string
	}{
		"validation fails":     {1, `{"fps":0}`, "fps must be positive"},
		"schema newer than us": {2, `{"fps":30}`, "newer than this build"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			c, _ := newClient(t, serve(t, f), t.TempDir(), nil)
			start(t, c)
			before := validations.Load()

			f.set(4, tc.schema, tc.payload)
			eventually(t, "the rejection report", func() bool { return f.reported(4, configv1.AppliedStatus_APPLIED_STATUS_REJECTED) != nil })
			if r := f.reported(4, configv1.AppliedStatus_APPLIED_STATUS_REJECTED); !strings.Contains(r.GetError(), tc.reason) {
				t.Fatalf("reason = %q", r.GetError())
			}
			if version(c) != 3 {
				t.Fatalf("the old config was lost: %+v", c.Current())
			}
			if tc.schema > 1 && validations.Load() != before {
				t.Fatal("Validate saw a schema this build does not know")
			}
			h, _ := f.calls()
			eventually(t, "more polls", func() bool { n, _ := f.calls(); return n >= h+4 })
			if _, get := f.calls(); get != 2 {
				t.Fatalf("GetConfig calls = %d, want 2 (a rejected version is not fetched again)", get)
			}
		})
	}
}

func TestRestartRequiredWaitsInPendingAndIsPromotedAtTheNextStart(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	restart := func(o *Options[*cfg]) {
		o.RestartRequired = func(old, next *cfg) bool { return old.Model != next.Model }
	}
	c, _ := newClient(t, serve(t, f), dir, restart)
	start(t, c)

	f.set(5, 1, `{"fps":15,"model":"b"}`)
	eventually(t, "the pending report", func() bool { return f.reported(5, configv1.AppliedStatus_APPLIED_STATUS_PENDING_RESTART) != nil })
	if version(c) != 3 || c.Current().Value.Model != "a" {
		t.Fatalf("a restart-required change was swapped: %+v", c.Current())
	}
	if _, err := os.Stat(filepath.Join(dir, pendingFile)); err != nil {
		t.Fatal(err)
	}
	c.Close()

	next, _ := newClient(t, deadURL(t), dir, restart)
	start(t, next)
	if s := next.Current(); s == nil || s.Version != 5 || s.Value.Model != "b" {
		t.Fatalf("pending not promoted: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, pendingFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending file left behind: %v", err)
	}
	again, _ := newClient(t, deadURL(t), dir, restart)
	start(t, again)
	if version(again) != 5 {
		t.Fatalf("last-good was not updated: %+v", again.Current())
	}
}

func TestAnUndeliveredReportIsRetriedAndNeverBlocksTheConfig(t *testing.T) {
	f := newFake()
	f.reportErr = connect.NewError(connect.CodeUnavailable, errors.New("down"))
	c, _ := newClient(t, serve(t, f), t.TempDir(), nil)
	start(t, c)
	if version(c) != 3 {
		t.Fatalf("current = %+v", c.Current())
	}
	f.mu.Lock()
	f.reportErr = nil
	f.mu.Unlock()
	eventually(t, "the retried report", func() bool { return f.reported(3, configv1.AppliedStatus_APPLIED_STATUS_APPLIED) != nil })
}

func TestARefusedCredentialKeepsServingBacksOffAndNeverLogsTheToken(t *testing.T) {
	f := newFake()
	c, l := newClient(t, serve(t, f), t.TempDir(), nil)
	start(t, c)
	f.mu.Lock()
	f.wantToken = "rotated" // the device was revoked
	f.mu.Unlock()
	h0, _ := f.calls()

	time.Sleep(400 * time.Millisecond)
	h1, _ := f.calls()
	if n := h1 - h0; n < 2 || n > 12 { // a 10 ms hot loop would make about 40
		t.Fatalf("%d polls in 400 ms: it must keep trying, with backoff", n)
	}
	if version(c) != 3 {
		t.Fatalf("the last good config was dropped: %+v", c.Current())
	}
	if out := l.String(); !strings.Contains(out, "credential was refused") || strings.Contains(out, token) {
		t.Fatalf("log: %s", out)
	}
}

func TestCurrentIsRaceFreeWhileTheLoopSwaps(t *testing.T) {
	f := newFake()
	c, _ := newClient(t, serve(t, f), t.TempDir(), nil)
	start(t, c)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				if s := c.Current(); s == nil || s.Value == nil {
					t.Error("nil snapshot")
					return
				}
			}
		}
	})
	for v := int64(10); v < 25; v++ {
		f.set(v, 1, `{"fps":20}`)
		eventually(t, "the head", func() bool { return version(c) == v })
	}
	close(stop)
	wg.Wait()
}

func TestNewRequiresItsOptions(t *testing.T) {
	ok := Options[*cfg]{BaseURL: "http://127.0.0.1:1", DeviceID: "d", Token: func() string { return "t" }, Dir: t.TempDir(), SchemaMax: 1, Validate: validate}
	for name, mut := range map[string]func(*Options[*cfg]){
		"no url": func(o *Options[*cfg]) { o.BaseURL = "" }, "no device": func(o *Options[*cfg]) { o.DeviceID = "" },
		"no token": func(o *Options[*cfg]) { o.Token = nil }, "no dir": func(o *Options[*cfg]) { o.Dir = "" },
		"no schema max": func(o *Options[*cfg]) { o.SchemaMax = 0 }, "no validate": func(o *Options[*cfg]) { o.Validate = nil },
	} {
		o := ok
		mut(&o)
		if _, err := New(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := New(ok); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkCurrent(b *testing.B) {
	c, err := New(Options[*cfg]{BaseURL: "http://127.0.0.1:1", DeviceID: "d", Token: func() string { return "t" }, Dir: b.TempDir(), SchemaMax: 1, Validate: validate})
	if err != nil {
		b.Fatal(err)
	}
	c.cur.Store(&Snapshot[*cfg]{Version: 1, SchemaVersion: 1, Value: &cfg{FPS: 15}})
	b.ReportAllocs()
	var fps int
	for b.Loop() {
		fps += c.Current().Value.FPS
	}
	_ = fps
}
