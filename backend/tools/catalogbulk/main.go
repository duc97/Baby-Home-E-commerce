// Command catalogbulk turns a crawl (tools/catalogcrawl output) into a catalogseed sources file:
// categories, brands, ages, weights, shelf lives and the promotion flag are worked out from the
// product pages' names and sections. English names cannot be: they are listed in -todo, and once
// they are supplied in -translations the tool is run again. The output is derived from
// third-party pages, so it belongs in a gitignored place (.build/), never in the repository.
//
//	go run ./tools/catalogbulk -crawled ../.build/catalog-bulk/crawled \
//	  -base services/catalog/seed/sources.json -translations ../.build/catalog-bulk/en.json \
//	  -todo ../.build/catalog-bulk/todo.json -out ../.build/catalog-bulk/seed-sources.json
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

func main() {
	crawled := flag.String("crawled", "", "crawler output directory (its products.json)")
	base := flag.String("base", "services/catalog/seed/sources.json", "the committed catalog, whose brands and categories are kept")
	tr := flag.String("translations", "", "JSON object: product key -> English name")
	todo := flag.String("todo", "", "where to write the names that still need an English translation")
	out := flag.String("out", "", "where to write the sources file")
	flag.Parse()

	if err := run(*crawled, *base, *tr, *todo, *out); err != nil {
		fmt.Fprintln(os.Stderr, "catalogbulk:", err)
		os.Exit(1)
	}
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- operator-supplied path
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func run(crawledDir, basePath, trPath, todoPath, outPath string) error {
	if crawledDir == "" || outPath == "" || todoPath == "" {
		return errors.New("-crawled, -todo and -out are required")
	}
	in := input{crawled: map[string]crawledRec{}, en: map[string]string{}}
	if err := readJSON(filepath.Join(crawledDir, "products.json"), &in.crawled); err != nil {
		return err
	}
	if err := readJSON(basePath, &in.base); err != nil {
		return err
	}
	if trPath != "" {
		if err := readJSON(trPath, &in.en); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	res := build(in)
	fmt.Printf("%d crawled, %d ready, %d need an English name, %d skipped\n", len(in.crawled), len(res.out.Products), len(res.todo), len(res.skipped))
	reasons := map[string]int{}
	for _, why := range res.skipped {
		reasons[why]++
	}
	for why, n := range reasons {
		fmt.Printf("  skipped %4d: %s\n", n, why)
	}
	cats := make([]string, 0, len(res.perCat))
	for c := range res.perCat {
		cats = append(cats, c)
	}
	slices.Sort(cats)
	for _, c := range cats {
		fmt.Printf("  %-14s %5d\n", c, res.perCat[c])
	}

	if len(res.todo) > 0 {
		if err := writeJSON(todoPath, res.todo); err != nil {
			return err
		}
		fmt.Printf("wrote %s: translate those names, add them to -translations, run again\n", todoPath)
		return nil
	}
	if err := writeJSON(outPath, res.out); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", outPath)
	return nil
}
