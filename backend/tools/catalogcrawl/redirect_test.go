package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// get checks https, the host and robots.txt on the URL it is given. A redirect is a second URL
// the server chooses, so it must pass the same checks or the guarantees are void.
func TestRedirectsStayOnTheSameHostAndObeyRobots(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			_, _ = fmt.Fprint(w, "User-agent: *\nDisallow: /private\n")
		case "/old":
			http.Redirect(w, r, srv.URL+"/new", http.StatusFound)
		case "/new":
			_, _ = fmt.Fprint(w, "ok")
		case "/evil":
			http.Redirect(w, r, "https://elsewhere.invalid/x", http.StatusFound)
		case "/downgrade":
			http.Redirect(w, r, "http://"+strings.TrimPrefix(srv.URL, "https://")+"/new", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, srv.URL+"/loop", http.StatusFound)
		case "/hop":
			http.Redirect(w, r, srv.URL+"/private/data", http.StatusFound)
		case "/private/data":
			_, _ = fmt.Fprint(w, "secret")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := newCrawler(srv.Client(), 0, 1)

	if body, _, err := c.get(srv.URL+"/old", 1<<10); err != nil || string(body) != "ok" {
		t.Errorf("a redirect inside the same host is fine: %q, %v", body, err)
	}
	for path, why := range map[string]string{
		"/evil":      "another host",
		"/downgrade": "plain http",
		"/loop":      "more than three hops",
		"/hop":       "a path robots.txt disallows",
	} {
		if body, _, err := c.get(srv.URL+path, 1<<10); err == nil {
			t.Errorf("redirect to %s was followed and returned %q", why, body)
		}
	}
}

// A page's JSON-LD may name images on any host; only the site's own host is fetched.
func TestImagesComeOnlyFromThePagesHost(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/p/item-1.html":
			_, _ = fmt.Fprintf(w, `<script type="application/ld+json">{"@type":"Product","name":"Item","offers":{"price":"1000"},
				"image":["https://elsewhere.invalid/a.jpg","%s/img/b.jpg"]}</script>`, srv.URL)
		case "/img/b.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("jpeg"))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := newCrawler(srv.Client(), 0, 5)

	rec, err := c.crawl(srv.URL+"/p/item-1.html", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Files) != 1 || !strings.HasSuffix(rec.Files[0], ".jpg") {
		t.Errorf("files = %v, want only the same-host image", rec.Files)
	}
}

func TestRunRejectsUnsafeKeys(t *testing.T) {
	for _, key := range []string{"../x", "a/b", "", "a b", "c0001\n"} {
		dir := t.TempDir()
		src := filepath.Join(dir, "sources.json")
		body := fmt.Sprintf(`{"site":"https://x.test","products":[{"key":%q,"path":"a/b-1.html"}]}`, key)
		if err := os.WriteFile(src, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := run(src, filepath.Join(dir, "out"), 0, 1, false); err == nil || !strings.Contains(err.Error(), "key") {
			t.Errorf("key %q: run() = %v, want a key error before any request", key, err)
		}
	}
}
