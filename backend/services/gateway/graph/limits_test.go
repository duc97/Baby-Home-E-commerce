package graph_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// refused asserts the query was rejected with code before any catalog call.
func refused(t *testing.T, f *fake, query, wantCode string) {
	t.Helper()
	r, _ := run(t, f, query)
	if got := code(r); got != wantCode {
		t.Errorf("code = %v, want %s (errors %+v)", got, wantCode, r.Errors)
	}
	if f.bySlug+f.list+f.cats+len(f.productIDs)+len(f.catIDs) != 0 {
		t.Errorf("catalog was called for a refused query: %+v", f)
	}
}

// nestedFragments is a query `levels` spreads deep: the schema has no self-referencing type.
func nestedFragments(levels int) string {
	var b strings.Builder
	b.WriteString(`{ categories(locale: VI) { ...f0 } }`)
	for i := 0; i < levels; i++ {
		next := fmt.Sprintf("...f%d", i+1)
		if i == levels-1 {
			next = "id"
		}
		fmt.Fprintf(&b, " fragment f%d on Category { %s }", i, next)
	}
	return b.String()
}

func TestAQueryNestedTooDeepIsRefused(t *testing.T) {
	refused(t, &fake{}, nestedFragments(15), "GRAPHQL_VALIDATION_FAILED")
}

func TestAFragmentCycleDoesNotCrashTheDepthRule(t *testing.T) {
	r, _ := run(t, &fake{}, `{ categories(locale: VI) { ...a } } fragment a on Category { ...a }`)
	if len(r.Errors) == 0 {
		t.Error("a fragment cycle was accepted")
	}
}

func TestTheDeepestQueryOfTheSchemaPasses(t *testing.T) {
	f := &fake{page: &model.ProductConnection{Nodes: []*model.Product{{ID: "p1", CategoryID: "c1"}}, PageInfo: &model.PageInfo{}}}
	r, _ := run(t, f, `{ products(locale: VI, first: 24) { nodes { category { slugs { slug } } } } }`)
	if len(r.Errors) != 0 {
		t.Errorf("errors: %+v", r.Errors)
	}
}

func TestAliasBombsAndHugePagesAreRefused(t *testing.T) {
	alias := func(n int) string {
		var b strings.Builder
		b.WriteString("{")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, " a%d: products(locale: VI, first: 100) { nodes { id } }", i)
		}
		return b.String() + " }"
	}
	refused(t, &fake{}, alias(20), "COMPLEXITY_LIMIT_EXCEEDED")
	refused(t, &fake{}, `{ products(locale: VI, first: 100000) { nodes { id } } }`, "COMPLEXITY_LIMIT_EXCEEDED")
}

func TestARealCatalogPagePasses(t *testing.T) {
	f := &fake{page: &model.ProductConnection{Nodes: []*model.Product{{ID: "p1", CategoryID: "c1"}}, PageInfo: &model.PageInfo{}}}
	r, logs := run(t, f, `{ products(locale: VI, first: 24) { nodes { id name slug locale description brandId categoryId listingPrice
	  category { id name slug path } skus { id code variantLabel isActive } slugs { locale slug } } pageInfo { hasNextPage endCursor } } }`)
	if len(r.Errors) != 0 || f.list != 1 {
		t.Errorf("errors %+v (%s), list calls %d", r.Errors, logs, f.list)
	}
}

func TestAQueryWithTooManyTokensIsRefusedBeforeValidation(t *testing.T) {
	// A long default value costs tokens but no complexity, so only the parser limit stops it.
	huge := `query Q($a: [Int!] = [` + strings.Repeat("1,", 3000) + `]) { categories(locale: VI) { id } }`
	r, _ := run(t, &fake{}, huge)
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Message, "token") {
		t.Errorf("errors: %+v", r.Errors)
	}
}

func TestAFragmentFanOutIsRefusedFast(t *testing.T) {
	// 10 levels (within the depth limit), 10 spreads per level: 10^7 fields once expanded, in
	// under 700 bytes.
	var b strings.Builder
	b.WriteString(`{ categories(locale: VI) { ...f0 } }`)
	for i := 0; i < 7; i++ {
		fmt.Fprintf(&b, " fragment f%d on Category { %s }", i, strings.Repeat(fmt.Sprintf("...f%d ", i+1), 10))
	}
	b.WriteString(" fragment f7 on Category { id }")
	start := time.Now()
	refused(t, &fake{}, b.String(), "GRAPHQL_VALIDATION_FAILED")
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("took %v: the expansion was walked, not cut off", d)
	}
}

func TestNestingIsRefusedOneLevelPastTheLimit(t *testing.T) {
	// categories + n spreads + id = n+2 levels; the limit is 10.
	if r, _ := run(t, &fake{}, nestedFragments(8)); len(r.Errors) != 0 {
		t.Errorf("10 levels refused: %+v", r.Errors)
	}
	refused(t, &fake{}, nestedFragments(9), "GRAPHQL_VALIDATION_FAILED")
}
