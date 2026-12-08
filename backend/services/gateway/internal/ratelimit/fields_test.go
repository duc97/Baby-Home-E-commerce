package ratelimit

import (
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
)

// A root field missing from the table falls into the tight "unlisted" bucket: a new field must be
// priced on purpose, and a write must never be priced like a read.
func TestEveryRootFieldHasItsOwnLimit(t *testing.T) {
	schema := graph.NewExecutableSchema(graph.Config{}).Schema()
	for _, root := range []string{"Query", "Mutation"} {
		def := schema.Types[root]
		if def == nil || len(def.Fields) == 0 {
			t.Fatalf("no %s fields found", root)
		}
		for _, f := range def.Fields {
			if strings.HasPrefix(f.Name, "__") {
				continue
			}
			lim, ok := limits[f.Name]
			if !ok {
				t.Errorf("%s.%s is not in the rate limit table", root, f.Name)
			}
			if root == "Mutation" && lim.Every < limits["products"].Every*10 {
				t.Errorf("mutation %s is limited like a read: %+v", f.Name, lim)
			}
		}
	}
}
