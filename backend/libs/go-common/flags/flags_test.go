package flags

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

const (
	flag      = "search_disabled"
	testToken = "default:development.test-token"
)

// fakeUnleash serves what the SDK polls (GET /api/client/features) and only to the right token.
type fakeUnleash struct {
	srv     *httptest.Server
	on      atomic.Bool
	hang    atomic.Bool
	release chan struct{}
}

func newFake(t *testing.T) *fakeUnleash {
	t.Helper()
	f := &fakeUnleash{release: make(chan struct{})}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/client/features" || r.Header.Get("Authorization") != testToken {
			http.Error(w, "unexpected request", http.StatusUnauthorized)
			return
		}
		if f.hang.Load() { // accepts the connection and never answers
			select {
			case <-f.release:
			case <-r.Context().Done():
			}
			return
		}
		enabled := "false"
		if f.on.Load() {
			enabled = "true"
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"version":2,"features":[{"name":"`+flag+`","type":"kill-switch","enabled":`+enabled+
			`,"strategies":[{"name":"default"}]}]}`)
	}))
	t.Cleanup(f.srv.Close)
	t.Cleanup(func() { close(f.release) }) // runs first: Close waits for handlers
	return f
}

func (f *fakeUnleash) url() string { return f.srv.URL + "/api" }

func openClient(t *testing.T, url string) *Client {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir()) // the SDK's backup file lives there: no state shared between tests
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var tok config.SecretFile
	if err := tok.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	c, err := open(url, tok, "flags-test", slog.New(slog.NewTextHandler(io.Discard, nil)), 100*time.Millisecond, 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func eventually(t *testing.T, c *Client, def, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for c.Enabled(context.Background(), flag, def) != want {
		if time.Now().After(deadline) {
			t.Fatalf("Enabled(def=%v) never became %v", def, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestToggleReachesARunningClient(t *testing.T) {
	f := newFake(t)
	c := openClient(t, f.url())
	f.on.Store(true)
	eventually(t, c, false, true) // def is false, so true can only come from the server
	f.on.Store(false)
	eventually(t, c, true, false)
}

func TestKeepsLastKnownValueWhenServerStops(t *testing.T) {
	f := newFake(t)
	f.on.Store(true)
	c := openClient(t, f.url())
	eventually(t, c, false, true)
	f.srv.CloseClientConnections()
	f.srv.Close()
	time.Sleep(600 * time.Millisecond) // several failed polls
	if !c.Enabled(context.Background(), flag, false) {
		t.Fatal("lost the last known value when the server went away")
	}
}

func TestUnreachableServerAnswersTheCallersDefault(t *testing.T) {
	f := newFake(t)
	url := f.url()
	f.srv.Close()
	start := time.Now()
	c := openClient(t, url)
	if time.Since(start) > time.Second {
		t.Fatalf("Open waited %v for a dead server", time.Since(start))
	}
	time.Sleep(300 * time.Millisecond)
	if !c.Enabled(context.Background(), flag, true) || c.Enabled(context.Background(), flag, false) {
		t.Fatal("a flag nobody could fetch must answer the default the caller passed")
	}
}

func TestHungServerDoesNotStopLaterPolls(t *testing.T) {
	f := newFake(t)
	f.hang.Store(true)
	f.on.Store(true)
	c := openClient(t, f.url())
	time.Sleep(700 * time.Millisecond)
	if c.Enabled(context.Background(), flag, false) {
		t.Fatal("answered true from a server that never answered")
	}
	f.hang.Store(false)
	eventually(t, c, false, true) // needs the HTTP timeout: without it the first poll waits forever
}

func TestOpenRejectsAnUnreadableToken(t *testing.T) {
	var tok config.SecretFile // zero value: no file
	if _, err := Open("http://127.0.0.1:1/api", tok, "x", slog.Default()); err == nil {
		t.Fatal("Open accepted a missing token file")
	}
}
