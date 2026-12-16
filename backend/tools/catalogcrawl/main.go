// Command catalogcrawl fetches the product pages listed in seed/sources.json and keeps their
// schema.org/Product metadata plus a few images, for dev seed data (backend-steps.html B2.2).
// Personal, non-commercial study use: the output directory is gitignored and nothing it
// produces is committed. Polite by construction: robots.txt is honoured for every host, one
// request at a time with a delay between all of them, a bot User-Agent, size limits, and
// already-crawled products are skipped on re-runs.
//
//	go run ./tools/catalogcrawl -sources services/catalog/seed/sources.json -out services/catalog/seed/crawled
//
// -discover N does not crawl: it lists up to N product pages (spread over the site's
// categories) from the site's sitemaps into a new -sources file, the same robots/delay rules
// applying. Crawl that file afterwards, with -out somewhere gitignored.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	userAgent    = "NhaBeLearningBot/0.1 (personal non-commercial study project)"
	robotsAgent  = "NhaBeLearningBot"
	maxPageBytes = 4 << 20
	maxImgBytes  = 5 << 20
)

type sourceItem struct {
	Key  string `json:"key"`
	Path string `json:"path"`
}

type sources struct {
	Site     string       `json:"site"`
	Products []sourceItem `json:"products"`
}

// crawled is one product as stored in products.json.
type crawled struct {
	product
	URL       string    `json:"url"`
	Files     []string  `json:"files"` // image files relative to the output dir, in page order
	CrawledAt time.Time `json:"crawled_at"`
}

type crawler struct {
	client    *http.Client
	delay     time.Duration
	last      time.Time
	robots    map[string]robots
	maxImages int
}

// maxRedirects is how many hops a response may chain through.
const maxRedirects = 3

// newCrawler wires client's redirect policy to the crawler's own checks.
func newCrawler(client *http.Client, delay time.Duration, maxImages int) *crawler {
	c := &crawler{client: client, delay: delay, robots: map[string]robots{}, maxImages: maxImages}
	client.CheckRedirect = c.checkRedirect
	return c
}

// checkRedirect applies to a redirect target what get applies to the first URL: https, the
// same host as the original request, and that host's robots.txt. Without it a server could send
// the crawler anywhere (plain http, another host, a disallowed path) and bypass all three.
func (c *crawler) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("more than %d redirects", maxRedirects)
	}
	if req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host {
		return fmt.Errorf("refusing a redirect to %s", req.URL.Redacted())
	}
	if req.URL.Path == "/robots.txt" { // fetching the rules themselves: robotsFor would recurse
		return nil
	}
	r, err := c.robotsFor(req.URL)
	if err != nil {
		return err
	}
	if !r.allowed(robotsTarget(req.URL)) {
		return fmt.Errorf("redirect target disallowed by %s/robots.txt", req.URL.Host)
	}
	return nil
}

// validKey is what a product key may look like: it names a directory under the output folder.
var validKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func main() {
	srcPath := flag.String("sources", "services/catalog/seed/sources.json", "list of product pages")
	out := flag.String("out", "services/catalog/seed/crawled", "output directory (gitignored)")
	delay := flag.Duration("delay", 1500*time.Millisecond, "pause between any two requests")
	discoverN := flag.Int("discover", 0, "instead of crawling, write up to N product pages found in -site's sitemaps to a new -sources file")
	site := flag.String("site", "", "with -discover: the site origin, e.g. https://example.com")
	maxImages := flag.Int("max-images", 3, "images kept per product")
	force := flag.Bool("force", false, "re-crawl products already in products.json")
	flag.Parse()

	var err error
	if *discoverN > 0 {
		err = runDiscover(*site, *srcPath, *delay, *discoverN)
	} else {
		err = run(*srcPath, *out, *delay, *maxImages, *force)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "catalogcrawl:", err)
		os.Exit(1)
	}
}

func runDiscover(site, srcPath string, delay time.Duration, n int) error {
	if site == "" {
		return errors.New("-discover needs -site")
	}
	c := newCrawler(&http.Client{Timeout: 20 * time.Second}, delay, 0)
	all, err := c.discover(site)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return errors.New("no product pages found in the sitemaps")
	}
	picked := pickSpread(all, n)
	if err := writeDiscovered(srcPath, strings.TrimRight(site, "/"), picked); err != nil {
		return err
	}
	fmt.Printf("%d product pages in the sitemaps, %d written to %s\n", len(all), len(picked), srcPath)
	return nil
}

func run(srcPath, out string, delay time.Duration, maxImages int, force bool) error {
	raw, err := os.ReadFile(srcPath) // #nosec G304 -- operator-supplied path
	if err != nil {
		return err
	}
	var src sources
	if err := json.Unmarshal(raw, &src); err != nil {
		return fmt.Errorf("%s: %w", srcPath, err)
	}
	for _, p := range src.Products {
		if !validKey.MatchString(p.Key) {
			return fmt.Errorf("%s: product key %q must match %s", srcPath, p.Key, validKey)
		}
	}
	dbPath := filepath.Join(out, "products.json")
	db := map[string]crawled{}
	if b, err := os.ReadFile(dbPath); err == nil { // #nosec G304 -- inside the output dir
		if err := json.Unmarshal(b, &db); err != nil {
			return fmt.Errorf("%s: %w", dbPath, err)
		}
	}

	c := newCrawler(&http.Client{Timeout: 20 * time.Second}, delay, maxImages)
	var failed []string
	for _, p := range src.Products {
		if _, done := db[p.Key]; done && !force {
			continue
		}
		rec, err := c.crawl(strings.TrimRight(src.Site, "/")+"/"+p.Path, filepath.Join(out, "images", p.Key))
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", p.Key, err)
			failed = append(failed, p.Key)
			continue
		}
		for i, f := range rec.Files {
			rel, _ := filepath.Rel(out, f)
			rec.Files[i] = rel
		}
		db[p.Key] = rec
		fmt.Printf("%-4s %-60.60s %9d VND  %d image(s)\n", p.Key, rec.Name, rec.Price, len(rec.Files))
		if err := save(dbPath, db); err != nil { // after each product: an interrupted run keeps its progress
			return err
		}
	}
	fmt.Printf("%d/%d products crawled\n", len(db), len(src.Products))
	if len(failed) > 0 {
		return fmt.Errorf("failed: %s", strings.Join(failed, ", "))
	}
	return nil
}

func save(path string, db map[string]crawled) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	b, err := json.MarshalIndent(db, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func (c *crawler) crawl(pageURL, imgDir string) (crawled, error) {
	body, _, err := c.get(pageURL, maxPageBytes)
	if err != nil {
		return crawled{}, err
	}
	p, ok := extractProduct(string(body))
	if !ok {
		return crawled{}, errors.New("no schema.org/Product on the page")
	}
	rec := crawled{product: p, URL: pageURL, CrawledAt: time.Now().UTC()}
	if err := os.MkdirAll(imgDir, 0o755); err != nil { //nolint:gosec // product images are public files: the image server runs as another user (infra media)
		return crawled{}, err
	}
	pageHost := ""
	if u, err := url.Parse(pageURL); err == nil {
		pageHost = u.Host
	}
	for i, img := range p.Images {
		if len(rec.Files) == c.maxImages {
			break
		}
		if u, err := url.Parse(img); err != nil || u.Host != pageHost { // JSON-LD may name any host
			fmt.Fprintf(os.Stderr, "  image %s: not on the page's host, skipped\n", img)
			continue
		}
		data, ctype, err := c.get(img, maxImgBytes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  image %s: %v\n", img, err)
			continue
		}
		ext, ok := imageExt(ctype)
		if !ok {
			fmt.Fprintf(os.Stderr, "  image %s: not an image (%s)\n", img, ctype)
			continue
		}
		file := filepath.Join(imgDir, fmt.Sprintf("%d%s", i+1, ext))
		if err := os.WriteFile(file, data, 0o644); err != nil { //nolint:gosec // as above
			return crawled{}, err
		}
		rec.Files = append(rec.Files, file)
	}
	return rec, nil
}

// get fetches u after checking the host's robots.txt and waiting out the delay.
func (c *crawler) get(u string, limit int64) ([]byte, string, error) {
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme != "https" {
		return nil, "", fmt.Errorf("refusing non-https URL %q", u)
	}
	r, err := c.robotsFor(parsed)
	if err != nil {
		return nil, "", err
	}
	if !r.allowed(robotsTarget(parsed)) {
		return nil, "", fmt.Errorf("disallowed by %s/robots.txt", parsed.Host)
	}
	return c.fetch(u, limit)
}

// robotsTarget is what robots.txt rules match against: path *and* query (RFC 9309 §2.2.2) —
// rules such as "Disallow: /*tab=" only ever match the query part.
func robotsTarget(u *url.URL) string {
	return u.RequestURI()
}

func (c *crawler) robotsFor(u *url.URL) (robots, error) {
	if r, ok := c.robots[u.Host]; ok {
		return r, nil
	}
	body, _, err := c.fetch("https://"+u.Host+"/robots.txt", 1<<20)
	var status statusError
	switch {
	case errors.As(err, &status) && status.code >= 400 && status.code < 500:
		body = nil // RFC 9309: no robots.txt (4xx) means no restrictions
	case err != nil:
		return robots{}, fmt.Errorf("robots.txt of %s: %w", u.Host, err) // unreachable: do not crawl
	}
	r := parseRobots(string(body), robotsAgent)
	c.robots[u.Host] = r
	return r, nil
}

type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("HTTP %d", e.code) }

func (c *crawler) fetch(u string, limit int64) ([]byte, string, error) {
	if wait := c.delay - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	defer func() { c.last = time.Now() }()

	// #nosec G704 -- u passed get's https and robots.txt checks; redirects are re-checked by checkRedirect
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.client.Do(req) // #nosec G107 G704 -- URLs come from our curated source list and its pages
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", statusError{resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(body)) > limit {
		return nil, "", fmt.Errorf("larger than %d bytes", limit)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

func imageExt(contentType string) (string, bool) {
	mt, _, _ := mime.ParseMediaType(contentType)
	switch mt {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/webp":
		return ".webp", true
	case "image/gif":
		return ".gif", true
	}
	return "", false
}
