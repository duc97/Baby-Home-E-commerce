package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	maxSitemaps     = 80       // sitemap files fetched per discovery: a site-wide index can list hundreds
	maxSitemapBytes = 20 << 20 // per file, also after gunzip
	maxDiscovered   = 100_000  // product pages kept in memory
)

// productPathRe is the shape of a product page on the source site: <category>/<slug>-<id>.html.
// Category pages (<category>.html) and every other page type do not match.
var productPathRe = regexp.MustCompile(`^/[a-z0-9-]+/[a-z0-9-]+-[0-9]+\.html$`)

// robotsSitemaps returns the Sitemap: lines of a robots.txt.
func robotsSitemaps(txt string) []string {
	var out []string
	for _, line := range strings.Split(txt, "\n") {
		line, _, _ = strings.Cut(line, "#")
		key, val, ok := strings.Cut(line, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "sitemap") {
			continue
		}
		if v := strings.TrimSpace(val); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// parseSitemap reads a sitemap index (children) or a URL set (pages), gzipped or not.
func parseSitemap(body []byte) (children, pages []string, err error) {
	if len(body) > 2 && body[0] == 0x1f && body[1] == 0x8b {
		zr, zerr := gzip.NewReader(bytes.NewReader(body))
		if zerr != nil {
			return nil, nil, fmt.Errorf("sitemap: %w", zerr)
		}
		defer func() { _ = zr.Close() }()
		if body, err = io.ReadAll(io.LimitReader(zr, maxSitemapBytes+1)); err != nil {
			return nil, nil, fmt.Errorf("sitemap: %w", err)
		}
		if len(body) > maxSitemapBytes {
			return nil, nil, fmt.Errorf("sitemap: larger than %d bytes once unzipped", maxSitemapBytes)
		}
	}
	var doc struct {
		Sitemaps []struct {
			Loc string `xml:"loc"`
		} `xml:"sitemap"`
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, nil, fmt.Errorf("sitemap: %w", err)
	}
	for _, s := range doc.Sitemaps {
		children = append(children, strings.TrimSpace(s.Loc))
	}
	for _, u := range doc.URLs {
		pages = append(pages, strings.TrimSpace(u.Loc))
	}
	return children, pages, nil
}

// productPath returns loc's path relative to site when loc is a plain product page URL on
// that same host. Anything else (other hosts, queries, escapes, ports, userinfo) is refused:
// the list is later turned back into URLs, so it must contain nothing but the path.
func productPath(site, loc string) (string, bool) {
	if strings.ContainsAny(loc, "?#%") {
		return "", false
	}
	base, err := url.Parse(site)
	if err != nil {
		return "", false
	}
	u, err := url.Parse(strings.TrimSpace(loc))
	if err != nil || u.Scheme != "https" || u.Host != base.Host || u.User != nil || !productPathRe.MatchString(u.Path) {
		return "", false
	}
	return u.Path[1:], true
}

// pickSpread returns up to n distinct paths spread evenly over the first path segment
// (the category), in a fixed order: the same input always gives the same pick, whatever
// its order. Within a category the pick is pseudo-random, so ids that are close together
// are not all taken.
func pickSpread(paths []string, n int) []string {
	if n <= 0 {
		return nil
	}
	uniq := slices.Clone(paths)
	slices.Sort(uniq)
	uniq = slices.Compact(uniq)
	bySeg := map[string][]string{}
	for _, p := range uniq {
		seg, _, _ := strings.Cut(p, "/")
		bySeg[seg] = append(bySeg[seg], p)
	}
	for _, group := range bySeg {
		slices.SortFunc(group, func(a, b string) int {
			if ha, hb := hash32(a), hash32(b); ha != hb {
				return int(ha>>1) - int(hb>>1)
			}
			return strings.Compare(a, b)
		})
	}
	segs := slices.Sorted(maps.Keys(bySeg))
	out := make([]string, 0, min(n, len(uniq)))
	for i := 0; len(out) < n && len(out) < len(uniq); i++ {
		for _, s := range segs {
			if i < len(bySeg[s]) && len(out) < n {
				out = append(out, bySeg[s][i])
			}
		}
	}
	return out
}

func hash32(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

// discover lists the product pages the site publishes in its sitemaps: robots.txt's
// Sitemap lines (else /sitemap.xml), following indexes on the same host. Every request
// goes through get, so robots.txt and the delay apply as for any page.
func (c *crawler) discover(site string) ([]string, error) {
	base, err := url.Parse(strings.TrimRight(site, "/"))
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return nil, fmt.Errorf("site %q must be an https URL", site)
	}
	origin := base.String()

	var queue []string
	body, _, err := c.fetch(origin+"/robots.txt", 1<<20)
	var status statusError
	switch {
	case err == nil:
		c.robots[base.Host] = parseRobots(string(body), robotsAgent)
		queue = robotsSitemaps(string(body))
	case errors.As(err, &status) && status.code >= 400 && status.code < 500:
		c.robots[base.Host] = robots{} // RFC 9309: no robots.txt means no restrictions
	default:
		return nil, fmt.Errorf("robots.txt of %s: %w", base.Host, err)
	}
	if len(queue) == 0 {
		queue = []string{origin + "/sitemap.xml"}
	}

	seen := map[string]bool{}
	found := map[string]bool{}
	fetched := 0
	for len(queue) > 0 && fetched < maxSitemaps && len(found) < maxDiscovered {
		sm := queue[0]
		queue = queue[1:]
		u, err := url.Parse(sm)
		if err != nil || u.Scheme != "https" || u.Host != base.Host || seen[sm] {
			continue
		}
		seen[sm] = true
		fetched++
		data, _, err := c.get(sm, maxSitemapBytes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sitemap %s: %v\n", sm, err)
			continue
		}
		children, pages, err := parseSitemap(data)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sitemap %s: %v\n", sm, err)
			continue
		}
		queue = append(queue, children...)
		for _, loc := range pages {
			if p, ok := productPath(origin, loc); ok {
				found[p] = true
			}
		}
	}
	if len(queue) > 0 && fetched >= maxSitemaps {
		fmt.Fprintf(os.Stderr, "warning: stopped after %d sitemaps, %d left unread: the pick covers only part of the site\n", fetched, len(queue))
	}
	if len(found) >= maxDiscovered {
		fmt.Fprintf(os.Stderr, "warning: stopped at %d product pages: the pick covers only part of the site\n", maxDiscovered)
	}
	return slices.Sorted(maps.Keys(found)), nil
}

// writeDiscovered writes the sources file the crawler reads: keys c0001, c0002... so they
// cannot collide with the committed catalog's p1..pN. It never overwrites an existing file.
func writeDiscovered(file, site string, paths []string) error {
	items := make([]sourceItem, len(paths))
	for i, p := range paths {
		items[i] = sourceItem{Key: fmt.Sprintf("c%04d", i+1), Path: p}
	}
	b, err := json.MarshalIndent(sources{Site: site, Products: items}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return err
	}
	// O_EXCL: creating the file is the existence check, so nothing can slip in between the two.
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- operator-supplied path
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s exists: refusing to overwrite it", file)
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
