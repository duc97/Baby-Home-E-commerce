package graph

import (
	"slices"
	"testing"
)

// A Viewer field the resolver does not fetch would silently resolve to its zero value.
func TestEveryViewerFieldIsFetchedByTheViewerResolver(t *testing.T) {
	fields := NewExecutableSchema(Config{}).Schema().Types["Viewer"].Fields
	if len(fields) < 5 {
		t.Fatalf("only %d Viewer fields found", len(fields))
	}
	for _, f := range fields {
		if !slices.Contains([]string{"id", "cart", "wishlist", "order", "orders", "loyalty"}, f.Name) /* their own resolvers */ && !slices.Contains(profileFields, f.Name) {
			t.Errorf("Viewer.%s is not in profileFields: add it there (and to the Profile call) or viewer will return its zero value", f.Name)
		}
	}
	for _, name := range profileFields {
		found := false
		for _, f := range fields {
			found = found || f.Name == name
		}
		if !found {
			t.Errorf("profileFields names %q, which Viewer does not have", name)
		}
	}
}
