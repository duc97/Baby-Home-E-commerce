package configclient

import (
	"context"
	"errors"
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
)

func startErr(t *testing.T, c *Client[*cfg]) error {
	t.Helper()
	t.Cleanup(c.Close)
	return c.Start(context.Background())
}

func TestAStalePendingNeverOverridesANewerLastGood(t *testing.T) {
	for name, tc := range map[string]struct {
		pending envelope
		want    int64
	}{
		"written for an older last-good": {envelope{Version: 5, Schema: 1, Base: 3, Payload: []byte(`{"fps":9}`)}, 6},
		"does not decode":                {envelope{Version: 7, Schema: 1, Base: 6, Payload: []byte(`{"fps":0}`)}, 6},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, lastGoodFile, seal(envelope{Version: 6, Schema: 1, Payload: []byte(`{"fps":15}`)}))
			put(t, dir, pendingFile, seal(tc.pending))
			c, _ := newClient(t, deadURL(t), dir, nil)
			if err := startErr(t, c); err != nil {
				t.Fatal(err)
			}
			if version(c) != tc.want {
				t.Fatalf("current = %+v", c.Current())
			}
			if exists(dir, pendingFile) {
				t.Fatal("the stale pending file was kept")
			}
		})
	}
}

func TestAnAnswerThatDoesNotMatchTheHeadIsRefusedAndNothingIsStoredOrReported(t *testing.T) {
	for name, answer := range map[string]func() *configv1.GetConfigResponse{
		"no config": func() *configv1.GetConfigResponse { return &configv1.GetConfigResponse{} },
		"another version": func() *configv1.GetConfigResponse {
			return &configv1.GetConfigResponse{Config: &configv1.Config{ScopeId: "site-a", Version: 9, SchemaVersion: 1, Payload: []byte(`{"fps":15}`)}}
		},
		"another scope": func() *configv1.GetConfigResponse {
			return &configv1.GetConfigResponse{Config: &configv1.Config{ScopeId: "other", Version: 3, SchemaVersion: 1, Payload: []byte(`{"fps":15}`)}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, dir := newFake(), t.TempDir()
			f.answer = answer
			c, _ := newClient(t, serve(t, f), dir, func(o *Options[*cfg]) { o.ScopeID = "site-a" })
			if err := startErr(t, c); err == nil {
				t.Fatal("started on a wrong answer")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.reports) != 0 || exists(dir, lastGoodFile) || c.Current() != nil {
				t.Fatalf("reports %d, last-good %v, current %+v", len(f.reports), exists(dir, lastGoodFile), c.Current())
			}
		})
	}
}

func TestStartRefetchesTheHeadAndAppliesADifferentPayloadOfTheSameVersion(t *testing.T) {
	seed := func(t *testing.T) string {
		dir := t.TempDir()
		put(t, dir, lastGoodFile, seal(envelope{Version: 3, Schema: 1, Payload: []byte(`{"fps":15,"model":"a"}`)}))
		return dir
	}
	t.Run("a restored database reused the number", func(t *testing.T) {
		f := newFake()
		f.set(3, 1, `{"fps":20,"model":"a"}`)
		c, _ := newClient(t, serve(t, f), seed(t), nil)
		if err := startErr(t, c); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the new payload", func() bool { return c.Current().Value.FPS == 20 })
	})
	t.Run("the same payload is left alone and fetched once", func(t *testing.T) {
		f := newFake()
		c, _ := newClient(t, serve(t, f), seed(t), nil)
		if err := startErr(t, c); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the refetch and later polls", func() bool { h, g := f.calls(); return g >= 1 && h >= 4 })
		if _, g := f.calls(); g != 1 || c.Current().Value.FPS != 15 {
			t.Fatalf("GetConfig calls = %d, current = %+v", g, c.Current().Value)
		}
	})
}

func TestStartFromDiskMakesNoNetworkCallAtOnce(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	put(t, dir, lastGoodFile, seal(envelope{Version: 3, Schema: 1, Payload: []byte(`{"fps":15}`)}))
	c, _ := newClient(t, serve(t, f), dir, func(o *Options[*cfg]) { o.Interval = time.Hour })
	if err := startErr(t, c); err != nil {
		t.Fatal(err)
	}
	if h, _ := f.calls(); h != 0 || version(c) != 3 {
		t.Fatalf("head calls = %d, current = %+v", h, c.Current())
	}
}

func TestTheNormalIntervalIsNotCappedByTheBackoff(t *testing.T) {
	c, _ := newClient(t, "http://127.0.0.1:1", t.TempDir(), func(o *Options[*cfg]) { o.Interval = 10 * time.Minute })
	for fails := range 8 {
		if d := c.delay(fails); d < 8*time.Minute || d > 12*time.Minute {
			t.Fatalf("delay(%d) = %v, want 10 min ±20%%", fails, d)
		}
	}
}

func TestBaseURLMustBeHTTPSUnlessLoopback(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://edge.example": true, "http://127.0.0.1:8090": true, "http://localhost:8090": true, "http://[::1]:8090": true,
		"http://edge.example": false, "http://10.0.0.5": false, "ftp://edge.example": false, "edge.example": false,
	} {
		_, err := New(Options[*cfg]{BaseURL: url, DeviceID: "d", Token: func() string { return "t" }, Dir: t.TempDir(), SchemaMax: 1, Validate: validate})
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok = %v", url, err, ok)
		}
	}
}

// AllowHTTP is for a service reading its config over the private network: plain http to a non-loopback host, still never ftp.
func TestAllowHTTPAcceptsPlainHTTPOnAPrivateName(t *testing.T) {
	for url, ok := range map[string]bool{"http://config:8081": true, "http://10.0.0.5:8081": true, "ftp://config": false} {
		_, err := New(Options[*cfg]{BaseURL: url, AllowHTTP: true, DeviceID: "d", Token: func() string { return "t" }, Dir: t.TempDir(), SchemaMax: 1, Validate: validate})
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok = %v", url, err, ok)
		}
	}
}

func TestARedirectIsAnError(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer target.Close()
	from := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL+r.URL.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer from.Close()
	c, _ := newClient(t, from.URL, t.TempDir(), nil)
	if err := startErr(t, c); err == nil || hits.Load() != 0 {
		t.Fatalf("err = %v, the redirect target was hit %d times", err, hits.Load())
	}
}

func TestAHungServerIsCutByTheRequestTimeoutWhateverTheHTTPClient(t *testing.T) {
	f := newFake()
	f.hang = make(chan struct{})
	t.Cleanup(func() { close(f.hang) })
	c, _ := newClient(t, serve(t, f), t.TempDir(), func(o *Options[*cfg]) {
		o.Timeout = 100 * time.Millisecond
		o.HTTPClient = &http.Client{} // no timeout of its own
	})
	done := make(chan error, 1)
	go func() { done <- startErr(t, c) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("started against a hung server")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Start was not cut by the request timeout")
	}
}

func TestATokenThatIsEmptyOrMalformedIsNeverSent(t *testing.T) {
	for _, bad := range []string{"", "has space", "line\r\nbreak"} {
		t.Run(strings.NewReplacer("\r", "CR", "\n", "LF", " ", "_").Replace(bad), func(t *testing.T) {
			f := newFake()
			c, l := newClient(t, serve(t, f), t.TempDir(), func(o *Options[*cfg]) { o.Token = func() string { return bad } })
			if err := startErr(t, c); err == nil {
				t.Fatal("started with a bad token")
			}
			if h, _ := f.calls(); h != 0 {
				t.Fatalf("%d calls reached the server", h)
			}
			if bad != "" && strings.Contains(l.String(), bad) {
				t.Fatalf("the token was logged: %s", l.String())
			}
		})
	}
}

func TestStartRunsOnceAndCloseIsSafeAtAnyTime(t *testing.T) {
	t.Run("a second Start is an error", func(t *testing.T) {
		c, _ := newClient(t, serve(t, newFake()), t.TempDir(), nil)
		if err := startErr(t, c); err != nil {
			t.Fatal(err)
		}
		if err := c.Start(context.Background()); err == nil {
			t.Fatal("a second Start was accepted")
		}
	})
	t.Run("Close before Start", func(t *testing.T) {
		c, _ := newClient(t, serve(t, newFake()), t.TempDir(), nil)
		c.Close()
		if err := c.Start(context.Background()); err == nil {
			t.Fatal("Start after Close was accepted")
		}
	})
	t.Run("Close racing Start", func(t *testing.T) {
		c, _ := newClient(t, serve(t, newFake()), t.TempDir(), nil)
		var wg sync.WaitGroup
		wg.Go(func() { _ = c.Start(context.Background()) })
		wg.Go(c.Close)
		wg.Wait()
		c.Close()
	})
}

func TestAConfigThatCannotBeSavedIsAppliedButNotReportedUntilItIs(t *testing.T) {
	f, dir := newFake(), filepath.Join(t.TempDir(), "state")
	c, l := newClient(t, serve(t, f), dir, nil)
	if err := os.RemoveAll(dir); err != nil || os.WriteFile(dir, []byte("x"), 0o600) != nil { // a file where the directory was
		t.Fatal("setup")
	}
	if err := startErr(t, c); err != nil {
		t.Fatalf("a config the API gave must start even if it cannot be saved: %v", err)
	}
	if version(c) != 3 || !strings.Contains(l.String(), "could not be saved") {
		t.Fatalf("current %+v, log %s", c.Current(), l.String())
	}
	eventually(t, "a poll after the failure", func() bool { h, _ := f.calls(); return h >= 3 })
	if f.reported(3, configv1.AppliedStatus_APPLIED_STATUS_APPLIED) != nil {
		t.Fatal("APPLIED was reported for a config that is not on disk")
	}
	if err := os.Remove(dir); err != nil || os.MkdirAll(dir, 0o700) != nil {
		t.Fatal("setup")
	}
	eventually(t, "the retried save and its report", func() bool {
		return exists(dir, lastGoodFile) && f.reported(3, configv1.AppliedStatus_APPLIED_STATUS_APPLIED) != nil
	})
}

func TestPendingSurvivesAFailedLastGoodWrite(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	c, l := newClient(t, serve(t, f), dir, func(o *Options[*cfg]) {
		o.RestartRequired = func(old, next *cfg) bool { return old.Model != next.Model }
	})
	if err := startErr(t, c); err != nil {
		t.Fatal(err)
	}
	f.set(5, 1, `{"fps":15,"model":"b"}`)
	eventually(t, "pending.json", func() bool { return exists(dir, pendingFile) })

	lg := filepath.Join(dir, lastGoodFile) // make the next last-good write fail: its target is a non-empty directory
	if err := os.Remove(lg); err != nil || os.Mkdir(lg, 0o700) != nil || os.WriteFile(filepath.Join(lg, "x"), nil, 0o600) != nil {
		t.Fatal("setup")
	}
	f.set(7, 1, `{"fps":15,"model":"a"}`) // same model as the running one: applied now
	eventually(t, "the failed save", func() bool { return strings.Contains(l.String(), "could not be saved") })
	if !exists(dir, pendingFile) {
		t.Fatal("pending.json was removed although last-good was not written")
	}
}

func TestTheChecksumCoversTheVersionAndTheFileIsCapped(t *testing.T) {
	payload := []byte(`{"fps":15}`)
	big := append([]byte(`{"fps":15,"pad":"`), append([]byte(strings.Repeat("x", 1<<20)), []byte(`"}`)...)...)
	for name, e := range map[string]envelope{
		"the version was changed after sealing": func() envelope { x := seal(envelope{Version: 3, Schema: 1, Payload: payload}); x.Version = 4; return x }(),
		"the schema was changed after sealing":  func() envelope { x := seal(envelope{Version: 3, Schema: 1, Payload: payload}); x.Schema = 2; return x }(),
		"over 1 MiB":                            seal(envelope{Version: 3, Schema: 1, Payload: big}),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, lastGoodFile, e)
			c, _ := newClient(t, deadURL(t), dir, func(o *Options[*cfg]) { o.SchemaMax = 2 })
			if err := startErr(t, c); err == nil || c.Current() != nil {
				t.Fatalf("a bad file was used: %v %+v", err, c.Current())
			}
		})
	}
}

func TestLeftoverTempFilesAreRemoved(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, lastGoodFile, seal(envelope{Version: 3, Schema: 1, Payload: []byte(`{"fps":15}`)}))
	for _, n := range []string{lastGoodFile + ".tmp123", pendingFile + ".tmp9"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("torn"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c, _ := newClient(t, deadURL(t), dir, nil)
	if err := startErr(t, c); err != nil {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.tmp*")); len(m) != 0 {
		t.Fatalf("left behind: %v", m)
	}
}

func TestAPanicInYourCodeIsARejectionWithItsReason(t *testing.T) {
	t.Run("Validate, after boot", func(t *testing.T) {
		f := newFake()
		c, _ := newClient(t, serve(t, f), t.TempDir(), func(o *Options[*cfg]) {
			o.Validate = func(s int32, p []byte) (*cfg, error) {
				if strings.Contains(string(p), "boom") {
					panic("validator bug")
				}
				return validate(s, p)
			}
		})
		if err := startErr(t, c); err != nil {
			t.Fatal(err)
		}
		f.set(4, 1, `{"fps":15,"model":"boom"}`)
		eventually(t, "the rejection", func() bool { return f.reported(4, configv1.AppliedStatus_APPLIED_STATUS_REJECTED) != nil })
		if version(c) != 3 {
			t.Fatalf("current = %+v", c.Current())
		}
	})
	t.Run("RestartRequired", func(t *testing.T) {
		f := newFake()
		c, _ := newClient(t, serve(t, f), t.TempDir(), func(o *Options[*cfg]) {
			o.RestartRequired = func(*cfg, *cfg) bool { panic("restart bug") }
		})
		if err := startErr(t, c); err != nil {
			t.Fatal(err)
		}
		f.set(4, 1, `{"fps":20}`)
		eventually(t, "the rejection", func() bool { return f.reported(4, configv1.AppliedStatus_APPLIED_STATUS_REJECTED) != nil })
	})
	t.Run("the first config's reason is in Start's error", func(t *testing.T) {
		f := newFake()
		f.set(1, 1, `{"fps":0}`)
		c, _ := newClient(t, serve(t, f), t.TempDir(), nil)
		if err := startErr(t, c); err == nil || !strings.Contains(err.Error(), "fps must be positive") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestANonRetryableReportIsDroppedAndAHungReportDoesNotHoldStart(t *testing.T) {
	t.Run("dropped", func(t *testing.T) {
		f := newFake()
		f.reportErr = connect.NewError(connect.CodeInvalidArgument, errors.New("no such version"))
		c, _ := newClient(t, serve(t, f), t.TempDir(), nil)
		if err := startErr(t, c); err != nil {
			t.Fatal(err)
		}
		eventually(t, "several polls", func() bool { h, _ := f.calls(); return h >= 6 })
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.reportCalls != 1 {
			t.Fatalf("the report was sent %d times, want 1", f.reportCalls)
		}
	})
	t.Run("hung", func(t *testing.T) {
		f := newFake()
		f.hangReport = make(chan struct{})
		t.Cleanup(func() { close(f.hangReport) })
		c, _ := newClient(t, serve(t, f), t.TempDir(), func(o *Options[*cfg]) {
			o.Timeout = 100 * time.Millisecond
			o.HTTPClient = &http.Client{}
		})
		done := make(chan error, 1)
		go func() { done <- startErr(t, c) }()
		select {
		case err := <-done:
			if err != nil || version(c) != 3 {
				t.Fatalf("err = %v, current = %+v", err, c.Current())
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a hung report held Start")
		}
	})
}
