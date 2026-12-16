package dynconfig

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

type tun struct {
	TTL    Duration       `json:"ttl"`
	Burst  int            `json:"burst"`
	Fields map[string]int `json:"fields"`
}

func defaults() tun {
	return tun{TTL: Duration(5 * time.Minute), Burst: 10, Fields: map[string]int{"a": 1, "b": 2}}
}

func validate(t tun) error {
	if t.Burst < 1 || t.Burst > 100 {
		return errors.New("burst out of bounds")
	}
	for k := range t.Fields {
		if k != "a" && k != "b" {
			return errors.New("unknown field")
		}
	}
	return nil
}

func source(t *testing.T) *Source[tun] {
	t.Helper()
	s, err := New(Options[tun]{Service: "x", Defaults: defaults(), Validate: validate, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGetIsTheDefaultsUntilAConfigIsApplied(t *testing.T) {
	s := source(t)
	if got := s.Get(); got.Burst != 10 || got.TTL != Duration(5*time.Minute) || got.Fields["b"] != 2 {
		t.Fatalf("%+v", got)
	}
	if err := s.Start(t.Context()); err != nil { // no URL: off, still the defaults
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		schema        int32
		ok            bool
		check         func(tun) bool
	}{
		{"partial keeps the other defaults", `{"burst": 20}`, 1, true, func(v tun) bool { return v.Burst == 20 && v.TTL == Duration(5*time.Minute) && v.Fields["a"] == 1 }},
		{"a map entry is changed, the others stay", `{"fields": {"a": 9}}`, 1, true, func(v tun) bool { return v.Fields["a"] == 9 && v.Fields["b"] == 2 }},
		{"a duration reads as text", `{"ttl": "30s"}`, 1, true, func(v tun) bool { return v.TTL == Duration(30*time.Second) }},
		{"an unknown key is refused", `{"burts": 20}`, 1, false, nil},
		{"an unknown map key is refused by Validate", `{"fields": {"zzz": 1}}`, 1, false, nil},
		{"out of bounds", `{"burst": 1000}`, 1, false, nil},
		{"a bad duration", `{"ttl": "soon"}`, 1, false, nil},
		{"a duration must be a string: a number is refused", `{"ttl": 200}`, 1, false, nil},
		{"trailing data", `{"burst": 20} {}`, 1, false, nil},
		{"not an object", `[]`, 1, false, nil},
		{"another schema", `{}`, 2, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, err := source(t).parse(tc.schema, []byte(tc.payload))
			if (err == nil) != tc.ok || tc.ok && !tc.check(v) {
				t.Fatalf("err=%v value=%+v", err, v)
			}
		})
	}
}

func TestDefaultsAreNeverMutatedByAPayload(t *testing.T) {
	s := source(t)
	if _, err := s.parse(1, []byte(`{"fields": {"a": 9}}`)); err != nil {
		t.Fatal(err)
	}
	if s.o.Defaults.Fields["a"] != 1 || s.Get().Fields["a"] != 1 {
		t.Fatal("a payload leaked into the defaults' map")
	}
}

func TestDefaultsOutOfBoundsAreABug(t *testing.T) {
	d := defaults()
	d.Burst = 0
	if _, err := New(Options[tun]{Service: "x", Defaults: d, Validate: validate}); err == nil {
		t.Fatal("defaults outside the bounds must fail at New")
	}
}

func TestGetIsRaceFree(t *testing.T) {
	s := source(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				_ = s.Get()
			}
		})
	}
	wg.Wait()
}

func BenchmarkGet(b *testing.B) {
	s, _ := New(Options[tun]{Service: "x", Defaults: defaults()})
	b.ReportAllocs()
	for b.Loop() {
		_ = s.Get()
	}
}

// The Vault template renders an empty token file until the operator stores the token: that must mean "off", with no request to config.
func TestAnEmptyTokenFileIsOff(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "config_token")
	if err := os.WriteFile(path, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var f config.SecretFile
	if err := f.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options[tun]{Service: "x", URL: srv.URL, TokenFile: f, Interval: 10 * time.Millisecond, Dir: t.TempDir(),
		Defaults: defaults(), Validate: validate, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if hits.Load() != 0 || s.Get().Burst != 10 {
		t.Fatalf("hits=%d got=%+v", hits.Load(), s.Get())
	}
}

// A rotated token belongs to a new device id (config never reuses a revoked one): the id is the service's choice, the scope stays its own.
func TestTheDeviceIDDefaultsToTheScopeAndCanBeOverridden(t *testing.T) {
	for _, tc := range []struct{ name, set, want string }{{"default", "", "svc-x"}, {"override", "svc-x-2", "svc-x-2"}} {
		t.Run(tc.name, func(t *testing.T) {
			got := make(chan string, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case got <- r.Header.Get("X-Device-Id"):
				default:
				}
				http.Error(w, "no", http.StatusUnauthorized)
			}))
			defer srv.Close()
			path := filepath.Join(t.TempDir(), "config_token")
			if err := os.WriteFile(path, []byte("tok\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			var f config.SecretFile
			if err := f.UnmarshalText([]byte(path)); err != nil {
				t.Fatal(err)
			}
			s, err := New(Options[tun]{Service: "x", URL: srv.URL, TokenFile: f, DeviceID: tc.set, Interval: 10 * time.Millisecond, Dir: t.TempDir(),
				Defaults: defaults(), Validate: validate, Logger: slog.New(slog.DiscardHandler)})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if err := s.Start(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case id := <-got:
				if id != tc.want {
					t.Fatalf("X-Device-Id %q, want %q", id, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no request reached config")
			}
		})
	}
}
