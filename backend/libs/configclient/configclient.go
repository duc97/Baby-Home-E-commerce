// Package configclient is the CV edge device's config cache (docs/backend-steps.html B13.1): it polls config's
// ConfigDeviceService through Envoy (Connect over HTTP; a device cannot reach NATS), keeps the running config as an
// immutable snapshot behind an atomic pointer, and survives a restart or an outage from files on disk.
//
// The rules a port to another language (a Python or C++ frame loop) must keep:
//
// Polling
//   - GetHead every Interval ±20%; on an error back off to 2x, 4x, ... up to max(5 minutes, Interval), also jittered. The
//     head's schema_version is ignored (the schema that counts is the one in GetConfig).
//   - Fetch whenever head != the version already settled (never "greater": a restored database can lower it), only through
//     GetConfig(version = head). Refuse the answer (an error, so a retry with backoff; nothing stored or reported) when it
//     has no config, another version than the head, or, when the scope is known, another scope.
//   - Every request has its own timeout (default 15 s) and a redirect is an error; the URL must be https (http only for
//     a loopback host); a token that is empty or has a space or a line break is never sent.
//   - Start with a copy on disk makes no network call: the first poll comes after a random wait of 0..Interval. Without a
//     copy, the first fetch is made at once, and Start fails if it cannot get one.
//
// Applying
//   - A payload whose schema_version is above SchemaMax, that fails Validate, or whose Validate or RestartRequired panics
//     is never applied: keep the old config, report REJECTED with the reason, and do not fetch that version again.
//   - A change that needs a restart is saved as pending.json (carrying the version of the last-good it was written
//     against), reported PENDING_RESTART and not swapped.
//   - Anything else is swapped, then saved as last-good.json. If the save fails the swap stays, the failure is logged
//     at Error, APPLIED is NOT reported, and the save is retried at each poll; pending.json is removed only once last-good
//     is written.
//   - Report every outcome (version and SchemaMax) after the poll, with a short timeout of its own; a failed report is
//     retried at the next poll, except INVALID_ARGUMENT, NOT_FOUND and FAILED_PRECONDITION, which are dropped.
//   - UNAUTHENTICATED (a revoked or wrong credential) keeps the last good config and backs off like any error.
//
// Files (both written atomically: temp file, fsync, rename, fsync of the directory; mode 0600, directory 0700)
//   - One JSON envelope: version, schema, base, payload and a SHA-256 over "version|schema|base|" + payload. A file that does
//     not parse, does not verify, or is over 1 MiB is ignored. Leftover *.tmp* files are deleted at start.
//   - At start: pending.json is promoted (becomes last-good, reported APPLIED) only if its base is the version of the
//     last-good on disk and it decodes; otherwise it is deleted. Then last-good is adopted if it decodes.
//   - At start with a copy, the first poll fetches the head's config even when the head equals the copy's version, and
//     applies it if its payload bytes differ from the copy's.
//
// Open item: the identity of a config is its version number. A database restored to an older state that reuses a number
// is noticed only at the next start (the refetch above), not by a device that keeps running.
//
// The payload carries secretRef names, never secrets: resolving them is the caller's job. Token must be safe to call
// from several goroutines. A Validate error must not echo payload text: it is sent to config and logged.
package configclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"

	configv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/config/v1/configv1connect"
)

const (
	lastGoodFile  = "last-good.json"
	pendingFile   = "pending.json"
	maxBackoff    = 5 * time.Minute
	maxResponse   = 1 << 20 // config caps a payload at 256 KiB
	maxFile       = 1 << 20
	reportTimeout = 5 * time.Second
)

// Snapshot is one immutable config: the frame loop calls Current once per frame and must not modify Value.
// SchemaVersion is the shape the payload was written in, for a loop that serves more than one.
type Snapshot[T any] struct {
	Version       int64
	SchemaVersion int32
	Value         T
}

// Options configures a Client. BaseURL (the edge), DeviceID, Token, Dir, Validate and SchemaMax are required.
type Options[T any] struct {
	BaseURL  string
	DeviceID string
	Token    func() string // the device's credential, read on every call so it can be rotated; goroutine-safe; never logged
	Dir      string        // holds last-good.json and pending.json
	ScopeID  string        // optional: a config that names another scope is refused
	// SchemaMax is the highest schema_version this build understands (reported to config, which refuses writes above the lowest one of a scope).
	SchemaMax int32
	// Validate decodes and checks a payload; an error rejects that version and must not echo payload text. T should be immutable once returned.
	Validate func(schema int32, payload []byte) (T, error)
	// RestartRequired says whether going from old to new needs a restart; nil means never.
	RestartRequired func(old, next T) bool
	// AllowHTTP accepts a plain http BaseURL on a private network (a backend service reading config:8081): the token then
	// crosses that network in the clear, as the services' own tokens do. Never for a URL that leaves it.
	AllowHTTP  bool
	HTTPClient *http.Client  // optional; copied, and its redirects are always refused
	Interval   time.Duration // default 30 s
	Timeout    time.Duration // per request, default 15 s
	Logger     *slog.Logger
}

// Client keeps the device's config current.
type Client[T any] struct {
	o   Options[T]
	api configv1connect.ConfigDeviceServiceClient
	cur atomic.Pointer[Snapshot[T]]

	// Owned by Start and then by the loop goroutine.
	handled  int64                          // the version whose outcome is settled
	raw      []byte                         // the running payload, to compare with the head's on the first poll
	verify   bool                           // the running config came from disk: compare it with the head's once
	onDisk   int64                          // the version of last-good.json (0: none)
	unsaved  *envelope                      // running but not yet saved
	owed     *configv1.ReportAppliedRequest // a report not delivered yet
	rejected string                         // why the last version was rejected

	mu      sync.Mutex // guards started, closed and cancel
	started bool
	closed  bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// envelope is the on-disk form. Base is the last-good version a pending file was written against.
type envelope struct {
	Version int64  `json:"version"`
	Base    int64  `json:"base,omitempty"`
	Schema  int32  `json:"schema"`
	Sum     string `json:"sum"`
	Payload []byte `json:"payload"`
}

func checksum(e envelope) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d|%d|%d|", e.Version, e.Schema, e.Base)
	_, _ = h.Write(e.Payload)
	return hex.EncodeToString(h.Sum(nil))
}

// New checks the options and builds a Client; nothing runs until Start.
func New[T any](o Options[T]) (*Client[T], error) {
	if o.BaseURL == "" || o.DeviceID == "" || o.Token == nil || o.Dir == "" || o.Validate == nil || o.SchemaMax < 1 {
		return nil, errors.New("configclient: BaseURL, DeviceID, Token, Dir, Validate and SchemaMax (>= 1) are required")
	}
	if u, err := url.Parse(o.BaseURL); err != nil || u.Scheme != "https" && (u.Scheme != "http" || !o.AllowHTTP && !loopback(u.Hostname())) {
		return nil, errors.New("configclient: BaseURL must be https (http only for a loopback host, or with AllowHTTP)")
	}
	if o.Interval <= 0 {
		o.Interval = 30 * time.Second
	}
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("configclient: %w", err)
	}
	hc := &http.Client{}
	if o.HTTPClient != nil {
		cp := *o.HTTPClient
		hc = &cp
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	auth := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			tok := o.Token()
			if tok == "" || strings.ContainsAny(tok, " \r\n") {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("the device token is empty or malformed"))
			}
			ctx, cancel := context.WithTimeout(ctx, o.Timeout)
			defer cancel()
			req.Header().Set("X-Device-Id", o.DeviceID)
			req.Header().Set("Authorization", "Bearer "+tok)
			return next(ctx, req)
		}
	})
	return &Client[T]{
		o:   o,
		api: configv1connect.NewConfigDeviceServiceClient(hc, o.BaseURL, connect.WithInterceptors(auth), connect.WithReadMaxBytes(maxResponse)),
	}, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// Current is the running config (nil before Start succeeds): one atomic load, no lock, no allocation.
func (c *Client[T]) Current() *Snapshot[T] { return c.cur.Load() }

// Start adopts what is on disk and serves it at once, or, with nothing usable on disk, fetches the first config before
// returning; it then runs the poll loop until ctx ends or Close. It fails only when there is no usable config at all: the
// caller must not start its pipeline then. A second Start, or Start after Close, is an error.
func (c *Client[T]) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started || c.closed {
		return errors.New("configclient: already started or closed")
	}
	c.loadDisk()
	wait := time.Duration(rand.Float64() * float64(c.o.Interval)) // #nosec G404 -- jitter, not security
	if c.cur.Load() == nil {
		err := c.poll(ctx)
		if err == nil {
			c.flush(ctx)
		}
		if c.cur.Load() == nil {
			if err == nil {
				err = fmt.Errorf("the first config was rejected: %s", c.rejected)
			}
			return fmt.Errorf("configclient: no usable config: %w", err)
		}
		wait = c.delay(0)
	}
	ctx, cancel := context.WithCancel(ctx) // #nosec G118 -- Close calls it
	c.cancel, c.started = cancel, true
	c.wg.Go(func() { c.loop(ctx, wait) })
	return nil
}

// Close stops the loop and waits for it; it is safe before Start, twice, and while Start runs.
func (c *Client[T]) Close() {
	c.mu.Lock()
	c.closed = true
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
	c.wg.Wait()
}

func (c *Client[T]) loop(ctx context.Context, wait time.Duration) {
	fails := 0
	for {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		err := c.poll(ctx)
		if err == nil {
			c.flush(ctx)
		}
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			fails++
			c.logFailure(err)
		default:
			fails = 0
		}
		wait = c.delay(fails)
	}
}

// delay is Interval (fails = 0) or Interval doubled per failure up to max(5 minutes, Interval), always jittered ±20%.
func (c *Client[T]) delay(fails int) time.Duration {
	limit := max(maxBackoff, c.o.Interval)
	d := c.o.Interval
	for i := 0; i < fails && d < limit; i++ {
		d *= 2
	}
	return time.Duration(float64(min(d, limit)) * (0.8 + 0.4*rand.Float64())) // #nosec G404 -- jitter, not security
}

func (c *Client[T]) logFailure(err error) {
	if connect.CodeOf(err) == connect.CodeUnauthenticated {
		c.o.Logger.Error("config: the device credential was refused; serving the last good config", "err", err)
		return
	}
	c.o.Logger.Warn("config: poll failed; serving the last good config", "err", err)
}

// poll settles the head once: it fetches and applies only when the head is not the version already settled, or on the
// first poll after a start from disk.
func (c *Client[T]) poll(ctx context.Context) error {
	c.retrySave()
	head, err := c.api.GetHead(ctx, connect.NewRequest(&configv1.GetHeadRequest{}))
	if err != nil {
		return err
	}
	want := head.Msg.GetVersion()
	if want == c.handled && !c.verify {
		return nil
	}
	got, err := c.api.GetConfig(ctx, connect.NewRequest(&configv1.GetConfigRequest{Version: want}))
	if err != nil {
		return err
	}
	cfg := got.Msg.GetConfig()
	if cfg == nil || cfg.GetVersion() != want || c.o.ScopeID != "" && cfg.GetScopeId() != "" && cfg.GetScopeId() != c.o.ScopeID {
		return errors.New("the config answer does not match the head")
	}
	if c.verify {
		c.verify = false
		if want == c.handled && bytes.Equal(cfg.GetPayload(), c.raw) {
			return nil
		}
	}
	return c.apply(cfg)
}

func (c *Client[T]) apply(cfg *configv1.Config) error {
	e := envelope{Version: cfg.GetVersion(), Schema: cfg.GetSchemaVersion(), Payload: cfg.GetPayload()}
	v, err := c.decode(e.Schema, e.Payload)
	var restart bool
	if cur := c.cur.Load(); err == nil && cur != nil && c.o.RestartRequired != nil {
		restart, err = c.restart(cur.Value, v)
	}
	switch {
	case err != nil:
		c.rejected = err.Error()
		c.o.Logger.Warn("config: version rejected", "version", e.Version, "reason", c.rejected)
		c.settle(e.Version, configv1.AppliedStatus_APPLIED_STATUS_REJECTED, c.rejected)
	case restart:
		e.Base = c.onDisk
		if err := c.write(pendingFile, e); err != nil {
			return err // not settled: the next poll tries again
		}
		c.settle(e.Version, configv1.AppliedStatus_APPLIED_STATUS_PENDING_RESTART, "")
	default:
		c.set(e, v)
		c.save(e)
	}
	return nil
}

// decode refuses a schema this build does not know before Validate sees it, and turns a panic into an error.
func (c *Client[T]) decode(schema int32, payload []byte) (v T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("validate panicked: %v", r)
		}
	}()
	if schema > c.o.SchemaMax {
		return v, fmt.Errorf("schema_version %d is newer than this build's %d", schema, c.o.SchemaMax)
	}
	return c.o.Validate(schema, payload)
}

func (c *Client[T]) restart(old, next T) (need bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("restart check panicked: %v", r)
		}
	}()
	return c.o.RestartRequired(old, next), nil
}

// set swaps the running config.
func (c *Client[T]) set(e envelope, v T) {
	c.cur.Store(&Snapshot[T]{Version: e.Version, SchemaVersion: e.Schema, Value: v})
	c.handled, c.raw = e.Version, e.Payload
}

// save makes the running config the one to boot from and reports it. A disk that cannot be written is loud, not fatal:
// the device keeps running what the operator just applied, but nothing claims it is applied until it is saved.
func (c *Client[T]) save(e envelope) {
	e.Base = 0
	if err := c.persist(e); err != nil {
		c.o.Logger.Error("config: last-good could not be saved; retried at the next poll", "version", e.Version, "err", err)
		c.unsaved = &e
		return
	}
	c.unsaved = nil
	c.settle(e.Version, configv1.AppliedStatus_APPLIED_STATUS_APPLIED, "")
}

// persist writes last-good and only then drops pending, whose base is the last-good it replaces.
func (c *Client[T]) persist(e envelope) error {
	if err := c.write(lastGoodFile, e); err != nil {
		return err
	}
	c.onDisk = e.Version
	if err := os.Remove(filepath.Join(c.o.Dir, pendingFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.o.Logger.Error("config: pending file could not be removed", "err", err)
	}
	return nil
}

func (c *Client[T]) retrySave() {
	if c.unsaved != nil {
		c.save(*c.unsaved)
	}
}

// loadDisk adopts a pending version only if it was written against the last-good that is on disk now, else last-good;
// anything unverified is ignored, and a pending file that is not used is deleted.
func (c *Client[T]) loadDisk() {
	dir := c.o.Dir
	if tmp, _ := filepath.Glob(filepath.Join(dir, "*.tmp*")); len(tmp) > 0 {
		for _, f := range tmp {
			_ = os.Remove(f)
		}
	}
	lg, lgOK := c.read(lastGoodFile)
	p, pOK := c.read(pendingFile)
	if lgOK {
		c.onDisk = lg.Version
	}
	if pOK && lgOK && p.Base == lg.Version {
		if v, err := c.decode(p.Schema, p.Payload); err == nil {
			c.set(p, v)
			c.verify = true
			p.Base = 0
			c.save(p)
			return
		}
	}
	_ = os.Remove(filepath.Join(dir, pendingFile))
	if lgOK {
		if v, err := c.decode(lg.Schema, lg.Payload); err == nil {
			c.set(lg, v)
			c.verify = true
		}
	}
}

// settle records an outcome to report.
func (c *Client[T]) settle(version int64, st configv1.AppliedStatus, reason string) {
	c.handled = version
	c.owed = &configv1.ReportAppliedRequest{Version: version, SchemaMax: c.o.SchemaMax, Status: st, Error: reason}
}

// flush delivers the owed report with its own short timeout; a failure is logged and retried at the next poll, never fatal.
func (c *Client[T]) flush(ctx context.Context) {
	if c.owed == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, min(reportTimeout, c.o.Timeout))
	defer cancel()
	_, err := c.api.ReportApplied(ctx, connect.NewRequest(c.owed))
	switch connect.CodeOf(err) {
	case connect.CodeUnknown: // no connect code: success (err == nil) or a transport failure
		if err == nil {
			c.owed = nil
			return
		}
	case connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition:
		c.o.Logger.Warn("config: report refused, dropped", "version", c.owed.GetVersion(), "err", err)
		c.owed = nil
		return
	}
	c.o.Logger.Warn("config: report not delivered; retried at the next poll", "err", err)
}

// write replaces the file atomically: a crash leaves the old file or the new one, never half of either.
func (c *Client[T]) write(name string, e envelope) (err error) {
	e.Sum = checksum(e)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(c.o.Dir, name+".tmp*") // mode 0600
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	if _, err = f.Write(b); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(c.o.Dir, name)); err != nil {
		return err
	}
	d, err := os.Open(c.o.Dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

// read returns a file that verifies (at most 1 MiB, parses, version >= 1, checksum matches); a missing file is silent, a bad one is logged.
func (c *Client[T]) read(name string) (e envelope, ok bool) {
	f, err := os.Open(filepath.Join(c.o.Dir, name)) // #nosec G304 -- a fixed name inside Dir
	if err == nil {
		var b []byte
		b, err = io.ReadAll(io.LimitReader(f, maxFile+1))
		_ = f.Close()
		if err == nil && (len(b) > maxFile || json.Unmarshal(b, &e) != nil || e.Version < 1 || e.Sum != checksum(e)) {
			c.o.Logger.Error("config: file ignored, it does not verify", "file", name)
			return envelope{}, false
		}
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			c.o.Logger.Error("config: file unreadable", "file", name, "err", err)
		}
		return envelope{}, false
	}
	return e, true
}
