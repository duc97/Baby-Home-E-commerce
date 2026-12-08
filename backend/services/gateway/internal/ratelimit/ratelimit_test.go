package ratelimit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

var secret = strings.Repeat("s", minSecret)

// registered stands in for trusted.Documents.Fields; "" is a request without a hash outside dev.
func registered(hash string) ([]string, bool) {
	f, ok := map[string][]string{"order": {"product", "someNewField"}, "page": {"product"}}[hash]
	return f, ok
}

func newLimiter(t testing.TB, url config.SecretFile, logs io.Writer) *Limiter {
	t.Helper()
	c, err := cache.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return New(c, registered, [][]byte{[]byte(secret)}, slog.New(slog.NewTextHandler(logs, nil)))
}

// send posts a request for the document with hash from peer, with headers.
func send(h http.Handler, hash, peer string, headers ...string) *http.Response {
	body := `{"extensions":{"persistedQuery":{"version":1,"sha256Hash":"` + hash + `"}}}`
	r := httptest.NewRequest(http.MethodPost, "/api/graphql", strings.NewReader(body))
	r.RemoteAddr = peer
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Result()
}

func status(h http.Handler, hash, peer string, headers ...string) int {
	return send(h, hash, peer, headers...).StatusCode
}

// read is the next handler: it records the body it read and the error after it.
type read struct {
	body []byte
	err  error
}

func (rd *read) ServeHTTP(_ http.ResponseWriter, r *http.Request) {
	rd.body, rd.err = io.ReadAll(r.Body)
}

func TestBucketHoldsABurstThenRefillsAtItsRate(t *testing.T) {
	cachetest.Run(t, func(t *testing.T, url config.SecretFile) {
		l := newLimiter(t, url, io.Discard)
		ctx, lim := context.Background(), Limit{Every: 200 * time.Millisecond, Burst: 3}
		for i := range 3 {
			if wait, err := l.allow(ctx, "test:k", lim); err != nil || wait != 0 {
				t.Fatalf("request %d: wait %v, %v", i, wait, err)
			}
		}
		wait, err := l.allow(ctx, "test:k", lim)
		if err != nil || wait <= 0 || wait > lim.Every {
			t.Fatalf("past the burst: wait %v, %v; want (0, %v]", wait, err, lim.Every)
		}
		if again, _ := l.allow(ctx, "test:k", lim); again < wait-20*time.Millisecond {
			t.Errorf("a refused request spent a token: wait went from %v to %v", wait, again)
		}
		time.Sleep(wait + 20*time.Millisecond) // the script rounds the wait
		if wait, err := l.allow(ctx, "test:k", lim); err != nil || wait != 0 {
			t.Errorf("after the wait: %v, %v", wait, err)
		}

		// A time left in the past (a key outliving its expiry) gives one burst, not credit.
		stale := cache.NewScript(`redis.call('SET', KEYS[1], 0) return 0`)
		if _, err := l.cache.Int(ctx, stale, []string{"test:old"}); err != nil {
			t.Fatal(err)
		}
		for range lim.Burst {
			_, _ = l.allow(ctx, "test:old", lim)
		}
		if wait, _ := l.allow(ctx, "test:old", lim); wait == 0 {
			t.Error("a stale key gave more than one burst")
		}

		// The key goes away once the bucket is full again: idle clients cost no memory.
		pttl := cache.NewScript(`return redis.call('PTTL', KEYS[1])`)
		if ms, err := l.cache.Int(ctx, pttl, []string{"test:k"}); err != nil || ms <= 0 || ms > int64(3*lim.Every/time.Millisecond) {
			t.Errorf("PTTL = %d, %v; want (0, %d]", ms, err, 3*lim.Every/time.Millisecond)
		}
	})
}

// B3.6 "Xong khi" 1: one client spending one operation's bucket can still use another.
func TestABucketIsPerFieldAndClient(t *testing.T) {
	h := newLimiter(t, cachetest.Start(t, cachetest.Servers["redis"]), io.Discard).Handler(&read{})
	// "order" is priced by its strictest field, someNewField (unlisted: a burst of 20).
	for i := range unlisted.Burst {
		if s := status(h, "order", "192.0.2.1:1"); s != http.StatusOK {
			t.Fatalf("request %d: %d", i, s)
		}
	}
	resp := send(h, "order", "192.0.2.1:1")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "1" ||
		!strings.Contains(string(body), `"code":"RATE_LIMITED"`) {
		t.Errorf("past the burst: %d, Retry-After %q, %s", resp.StatusCode, resp.Header.Get("Retry-After"), body)
	}
	if s := status(h, "page", "192.0.2.1:1"); s != http.StatusOK {
		t.Errorf("another operation: %d", s)
	}
	if s := status(h, "order", "192.0.2.2:1"); s != http.StatusOK {
		t.Errorf("another client: %d", s)
	}
}

func TestTheShopperIsTheEdgeHeaderOnlyWithTheSecret(t *testing.T) {
	h := newLimiter(t, cachetest.Start(t, cachetest.Servers["redis"]), io.Discard).Handler(&read{})
	const storefront = "10.0.0.5:4000"

	// "Xong khi" 2: shoppers behind the storefront's SSR do not share its address.
	for i := range 50 {
		if s := status(h, "nope", storefront, "CF-Connecting-IP", "198.51.100."+strconv.Itoa(i), EdgeSecretHeader, secret); s != http.StatusOK {
			t.Fatalf("shopper %d: %d", i, s)
		}
	}
	// "Xong khi" 4: a recreated storefront container (new address) changes nothing.
	for i := range unknown.Burst - 1 {
		_ = status(h, "nope", "10.0.0."+strconv.Itoa(10+i)+":4000", "CF-Connecting-IP", "198.51.100.0", EdgeSecretHeader, secret)
	}
	if s := status(h, "nope", "10.0.0.99:4000", "CF-Connecting-IP", "198.51.100.0", EdgeSecretHeader, secret); s != http.StatusTooManyRequests {
		t.Errorf("the same shopper through new storefront addresses: %d", s)
	}

	// "Xong khi" 3: without the secret, or with a wrong one, the header is ignored.
	for i := range unknown.Burst {
		_ = status(h, "nope", "203.0.113.7:1", "CF-Connecting-IP", "198.51.100."+strconv.Itoa(100+i))
	}
	if s := status(h, "nope", "203.0.113.7:1", "CF-Connecting-IP", "198.51.100.200", EdgeSecretHeader, secret+"x"); s != http.StatusTooManyRequests {
		t.Errorf("forged CF-Connecting-IP: %d", s)
	}
}

// The limiter must charge the document gqlgen will run: encoding/json matches a struct field's
// key in any case, gqlgen reads extensions as a map with exact keys.
func TestTheBucketIsTheDocumentThatRuns(t *testing.T) {
	l := &Limiter{fields: registered}
	for body, want := range map[string]string{
		`{"extensions":{"persistedQuery":{"sha256Hash":"order","Sha256Hash":"page"}}}`:                                     "someNewField",
		`{"extensions":{"persistedQuery":{"sha256Hash":"order"},"PERSISTEDQUERY":{"sha256Hash":"page"}}}`:                  "someNewField",
		`{"extensions":{"persistedQuery":{"Sha256Hash":"page"}}}`:                                                          "unknown",
		`{"extensions":{"persistedQuery":{"sha256Hash":"page"}}} {"extensions":{"persistedQuery":{"sha256Hash":"order"}}}`: "product",
		`[{"extensions":{"persistedQuery":{"sha256Hash":"page"}}}]`:                                                        "unknown",
	} {
		if bucket, _, _ := l.price([]byte(body)); bucket != want {
			t.Errorf("%s: bucket %q, want %q", body, bucket, want)
		}
	}
}

func TestASearchDocumentPricesAsTheSearchBucket(t *testing.T) {
	l := &Limiter{fields: func(string) ([]string, bool) { return []string{"products", "search"}, true }}

	bucket, limit, _ := l.price([]byte(`{"extensions":{"persistedQuery":{"sha256Hash":"s"}}}`))

	if bucket != "search" || limit != limits["search"] || limit.Every <= limits["products"].Every {
		t.Errorf("bucket %q limit %+v, want search and tighter than products", bucket, limit)
	}
}

func TestClientIP(t *testing.T) {
	secrets := [][]byte{[]byte(secret), []byte(strings.Repeat("n", minSecret))}
	for name, tc := range map[string]struct {
		peer, cf, secret, want string
	}{
		"peer":                    {"192.0.2.1:5", "", "", "192.0.2.1"},
		"edge":                    {"10.0.0.5:5", "198.51.100.1", secret, "198.51.100.1"},
		"next secret":             {"10.0.0.5:5", "198.51.100.1", strings.Repeat("n", minSecret), "198.51.100.1"},
		"no secret":               {"10.0.0.5:5", "198.51.100.1", "", "10.0.0.5"},
		"empty header, no secret": {"10.0.0.5:5", "", "", "10.0.0.5"},
		"bad header":              {"10.0.0.5:5", "not-an-ip", secret, "10.0.0.5"},
		"IPv6 by its /64":         {"10.0.0.5:5", "2001:db8:1:2:aaaa::1", secret, "2001:db8:1:2::/64"},
		"IPv6 peer":               {"[2001:db8:1:2:bbbb::9]:5", "", "", "2001:db8:1:2::/64"},
		"IPv4-mapped":             {"[::ffff:192.0.2.1]:5", "", "", "192.0.2.1"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("CF-Connecting-IP", tc.cf)
		r.Header.Set(EdgeSecretHeader, tc.secret)
		if got := clientIP(r, secrets); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestSecrets(t *testing.T) {
	long := strings.Repeat("a", minSecret)
	for text, wantErr := range map[string]bool{
		long + "\n":                      false,
		long + "\n" + long + "b\n":       false,
		"":                               true, // an empty secret would match an empty header
		long[1:]:                         true,
		long + "\n" + long + "\n" + long: true,
	} {
		if _, err := Secrets(text); (err != nil) != wantErr {
			t.Errorf("%q: err = %v", text, err)
		}
	}
}

// "Xong khi" 5: with the cache down every request goes through, with one warning per
// warnEvery, not one per request.
func TestADeadCacheLetsRequestsThrough(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // nothing listens there now
	var logs bytes.Buffer
	l := newLimiter(t, cachetest.File(t, "redis://"+addr), &logs)
	h := l.Handler(&read{})
	for i := range unknown.Burst * 3 {
		l.skipUntil.Store(0) // as if each request came after skipFor
		if s := status(h, "nope", "192.0.2.1:1"); s != http.StatusOK {
			t.Fatalf("request %d: %d", i, s)
		}
	}
	if n := strings.Count(logs.String(), "cache unreachable"); n != 1 {
		t.Errorf("%d warnings:\n%s", n, &logs)
	}
}

// A cache that hangs costs the first request its callTimeout; the rest skip it for skipFor.
func TestAHungCacheIsSkippedAfterItFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }() // held open, never answered
		}
	}()
	h := newLimiter(t, cachetest.File(t, "redis://"+ln.Addr().String()), io.Discard).Handler(&read{})
	start := time.Now()
	for range 20 {
		_ = status(h, "page", "192.0.2.1:1")
	}
	if took := time.Since(start); took > 5*callTimeout {
		t.Errorf("20 requests took %v", took)
	}
}

// A client hanging up is not the cache failing: no warning, and the cache is not skipped.
func TestAClientHangingUpIsNotACacheFailure(t *testing.T) {
	var logs bytes.Buffer
	l := newLimiter(t, cachetest.File(t, "redis://127.0.0.1:1"), &logs)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(`{"extensions":{"persistedQuery":{"sha256Hash":"page"}}}`))
	l.Handler(&read{}).ServeHTTP(httptest.NewRecorder(), r)
	if logs.Len() != 0 || l.skipUntil.Load() != 0 {
		t.Errorf("skipUntil %d, logs:\n%s", l.skipUntil.Load(), &logs)
	}
}

// In dev a query sent as text has no registered fields to be priced by: it is not counted.
func TestADevTextQueryIsNotCounted(t *testing.T) {
	var logs bytes.Buffer
	l := newLimiter(t, cachetest.File(t, "redis://127.0.0.1:1"), &logs)
	l.fields = func(string) ([]string, bool) { return nil, true } // trusted.Documents in dev
	l.Handler(&read{}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"{ x }"}`)))
	if logs.Len() != 0 {
		t.Errorf("the cache was called:\n%s", &logs)
	}
}

func TestTheNextHandlerGetsTheBodyAsItCame(t *testing.T) {
	got := &read{}
	h := newLimiter(t, cachetest.File(t, "redis://127.0.0.1:1"), io.Discard).Handler(got)

	body := `{"query":"{ x }","extensions":{"persistedQuery":{"sha256Hash":"page"}}}`
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	if string(got.body) != body || got.err != nil {
		t.Errorf("next read %q, %v", got.body, got.err)
	}

	// Past the size limit, gqlgen still sees the bytes that fit, then the error.
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Body = http.MaxBytesReader(w, r.Body, 10)
	h.ServeHTTP(w, r)
	var tooLarge *http.MaxBytesError
	if string(got.body) != body[:10] || !errors.As(got.err, &tooLarge) {
		t.Errorf("next read %q, %v", got.body, got.err)
	}
}

// The cost the limiter adds to every request: reading the body twice and one script call.
func BenchmarkHandler(b *testing.B) {
	body := `{"variables":{"slug":"sua-cong-thuc-so-1","locale":"VI"},"extensions":{"persistedQuery":{"version":1,"sha256Hash":"page"}}}`
	for name, h := range map[string]http.Handler{
		"without": &read{},
		"with":    newLimiter(b, cachetest.Start(b, cachetest.Servers["redis"]), io.Discard).Handler(&read{}),
	} {
		b.Run(name, func(b *testing.B) {
			i := 0
			for b.Loop() {
				i++
				r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
				r.RemoteAddr = "192.0." + strconv.Itoa(i/250%250) + "." + strconv.Itoa(i%250) + ":1" // a bucket per client: measure the cost, not refusals
				h.ServeHTTP(httptest.NewRecorder(), r)
			}
		})
	}
}

func TestRememberKeepsTheAddressTheLimiterWouldUse(t *testing.T) {
	for name, tc := range map[string]struct {
		remote string
		header map[string]string
		want   string
	}{
		"from the edge":                 {"10.0.0.1:1", map[string]string{"CF-Connecting-IP": "203.0.113.7", EdgeSecretHeader: secret}, "203.0.113.7"},
		"the header without the secret": {"10.0.0.1:1", map[string]string{"CF-Connecting-IP": "203.0.113.7"}, "10.0.0.1"},
		"an unreadable peer":            {"nonsense", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			r.RemoteAddr = tc.remote
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			var got string
			Remember([][]byte{[]byte(secret)})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = AddrFrom(r.Context()) })).ServeHTTP(nil, r)
			if got != tc.want {
				t.Errorf("address = %q, want %q", got, tc.want)
			}
		})
	}
}
