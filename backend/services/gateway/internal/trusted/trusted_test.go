package trusted_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/trusted"
)

func manifest(docs ...string) []byte {
	m := map[string]string{}
	for _, d := range docs {
		sum := sha256.Sum256([]byte(d))
		m[hex.EncodeToString(sum[:])] = d
	}
	b, _ := json.Marshal(m)
	return b
}

func TestNewRefusesABadManifest(t *testing.T) {
	good := `{ categories(locale: VI) { id } }`
	wrongHash, _ := json.Marshal(map[string]string{strings.Repeat("0", 64): good})
	deep := `{ categories(locale: VI) { ...f0 } }` // twelve spreads: past the nesting limit
	for i := 0; i < 12; i++ {
		next := "...f" + strconv.Itoa(i+1)
		if i == 11 {
			next = "id"
		}
		deep += " fragment f" + strconv.Itoa(i) + " on Category { " + next + " }"
	}
	for name, tc := range map[string]struct {
		manifest []byte
		wantErr  bool
	}{
		"empty":                {[]byte(`{}`), false},
		"good":                 {manifest(good), false},
		"not JSON":             {[]byte(`[`), true},
		"key is not the hash":  {wrongHash, true},
		"does not parse":       {manifest(`{ categories(`), true},
		"not valid for schema": {manifest(`{ nope }`), true},
		"fragment cycle":       {manifest(`{ categories(locale: VI) { ...a } } fragment a on Category { ...a }`), true},
		"too deep":             {manifest(deep), true},
		"two operations":       {manifest(`query A { categories(locale: VI) { id } } query B { product(slug: "x", locale: VI) { id } }`), true},
	} {
		_, err := newDocuments(tc.manifest, true)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, want error %v", name, err, tc.wantErr)
		}
	}
}

func newDocuments(m []byte, strict bool) (*trusted.Documents, error) {
	schema := graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}})
	return trusted.New(m, schema.Schema(), graph.ValidationRules(), strict, slog.New(slog.DiscardHandler))
}

// The rate limiter prices a request by these names, so an alias, a fragment or __typename must
// not change them.
func TestFieldsAreTheRootFieldsOfTheRegisteredDocument(t *testing.T) {
	doc := `query Page { __typename a: product(slug: "x", locale: VI) { id } ...F ... on Query { categories(locale: VI) { id } } }
fragment F on Query { products(locale: VI, first: 1) { nodes { id } } }`
	sum := sha256.Sum256([]byte(doc))
	hash := hex.EncodeToString(sum[:])

	for _, strict := range []bool{true, false} {
		d, err := newDocuments(manifest(doc), strict)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := d.Fields(hash); !ok || !slices.Equal(got, []string{"product", "products", "categories"}) {
			t.Errorf("strict=%v: registered = %q, %v", strict, got, ok)
		}
		if got, ok := d.Fields(strings.Repeat("0", 64)); ok {
			t.Errorf("strict=%v: unregistered = %q, ok", strict, got)
		}
		if got, ok := d.Fields(""); ok != !strict || got != nil {
			t.Errorf("strict=%v: no hash = %q, %v", strict, got, ok)
		}
	}
}
