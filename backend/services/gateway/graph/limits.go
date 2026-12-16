package graph

import (
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/validator/core"
	"github.com/vektah/gqlparser/v2/validator/rules"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// What one request may ask for, enforced before any resolver runs (docs/backend-plan.html §3.4).
// A catalog page of 24 full rows is ~600 complexity (100 rows ~2500), ~250 tokens, 5 levels deep.
const (
	maxTokens     = 3000
	maxComplexity = 3000
	maxDepth      = 10
	maxVisits     = 1000 // fields of a query with its fragments expanded; a catalog page is ~30
	callCost      = 10   // one round trip to catalog, before the rows it returns
	searchLimit   = 24   // rows `search` returns, which catalog caps
	// A write is a transaction on user: a document may hold only a few (3000 / 500).
	mutationCost = 500
	maxCartLines = 50 // the cart service's limits
	maxWishlist  = 200
	// Rows the reference lists return, with room: the two-level list has 34 provinces and a few hundred wards in the biggest.
	provinceRows, wardRows = 70, 400
)

// Limit applies the request limits to srv.
func Limit(srv *handler.Server) {
	srv.SetParserTokenLimit(maxTokens)
	srv.SetValidationRulesFn(ValidationRules)
	srv.Use(extension.FixedComplexityLimit(maxComplexity))
}

// Complexity prices the root fields by the work they cause: gqlgen's default of 1 per field
// would make `products(first: 100)` as cheap as `product(slug)`.
func Complexity() ComplexityRoot {
	var c ComplexityRoot
	c.Query.Product = func(child int, _ string, _ model.Locale) int { return callCost + child }
	c.Query.Article = func(child int, _ string, _ model.Locale) int { return callCost + child }
	c.Query.Articles = func(child int, _ model.Locale, first int, _ *string) int { return callCost + first*child } // the resolver refuses a first outside 1-50
	c.Query.Categories = func(child int, _ model.Locale) int { return callCost + child }
	c.Query.Search = func(child int, _ model.Locale, _ string) int { return callCost + searchLimit*child } // always at most 24 rows
	c.Query.Products = func(child int, _ model.Locale, first int, _, _ *string, _ model.ProductSort, _ *model.ProductFilter) int {
		// A negative first prices below 1, which gqlgen reads as "unpriced"; the resolver refuses it.
		return callCost + first*child
	}
	c.Query.Provinces = func(child int) int { return callCost + provinceRows*child }
	c.Query.Wards = func(child int, _ string) int { return callCost + wardRows*child }
	c.Query.Viewer = func(child int) int { return callCost + child }
	c.Viewer.Cart = func(child int) int { return 2*callCost + maxCartLines*child }                    // cart, then catalog; a line's product is one more batch
	c.Product.Rating = func(child int) int { return callCost + child }                                // one batched call per operation, but priced as one each: a list of them is capped by its own first
	c.Product.Reviews = func(child int, first int, _ *string) int { return 5*callCost + first*child } // one catalog call per product, never batched: a list of them stays small even for first: 1
	c.Viewer.Order = func(child int, _ string) int { return callCost + child }
	c.Viewer.Orders = func(child int, first int, _ *string) int { return callCost + first*child } // the resolver refuses a first outside 1-50
	c.Viewer.Loyalty = func(child int) int { return callCost + child }
	c.Mutation.AddToCart = func(child int, _ string, _ int, _ int64) int { return mutationCost + child }
	c.Mutation.SetCartItemQty = func(child int, _ string, _ int, _ int64) int { return mutationCost + child }
	c.Viewer.Wishlist = func(child int, _ model.Locale) int { return 2*callCost + maxWishlist*child }
	c.Mutation.AddToWishlist = func(int, string) int { return mutationCost }
	c.Mutation.RemoveFromWishlist = func(int, string) int { return mutationCost }
	c.Mutation.MergeCart = func(child int, _ string, _ []*model.GuestCartLineInput) int { return mutationCost + child }
	c.Mutation.CreateOrder = func(child int, _ model.CreateOrderInput) int { return 4*callCost + child }     // order, which asks user and catalog twice and then catalog again
	c.Mutation.CreateReview = func(child int, _ model.CreateReviewInput) int { return mutationCost + child } // catalog, which asks order
	c.Mutation.RemoveCartItem = func(child int, _ string) int { return mutationCost + child }
	c.Mutation.AddChild = func(child int, _ model.ChildInput) int { return mutationCost + child }
	c.Mutation.UpdateChild = func(child int, _ string, _ model.ChildInput) int { return mutationCost + child }
	c.Mutation.RemoveChild = func(int, string) int { return mutationCost }
	c.Mutation.AddAddress = func(child int, _ model.AddressInput) int { return mutationCost + child }
	c.Mutation.UpdateAddress = func(child int, _ string, _ model.AddressInput) int { return mutationCost + child }
	c.Mutation.RemoveAddress = func(int, string) int { return mutationCost }
	c.Mutation.SetDefaultAddress = func(child int, _ string) int { return mutationCost + child }
	c.Mutation.UpdateNotificationPreferences = func(child int, _ []*model.NotificationPreferenceInput) int { return mutationCost + child }
	return c
}

// ValidationRules are gqlparser's defaults plus a limit on how a query nests and expands.
func ValidationRules() *rules.Rules {
	r := rules.NewDefaultRules()
	r.AddRule("MaxDepth", func(events *core.Events, addError core.AddErrFunc) {
		events.OnOperation(func(_ *core.Walker, op *ast.OperationDefinition) {
			visits := maxVisits
			if tooBig(op.SelectionSet, maxDepth, &visits) {
				addError(core.Message("query nests deeper than %d levels or expands to more than %d fields", maxDepth, maxVisits))
			}
		})
	})
	return r
}

// tooBig reports whether set nests more than depth levels or, with every fragment spread
// expanded, holds more than *visits fields. The second bound matters: a few spreads of spreads
// is a small query that expands exponentially, here and in gqlgen's complexity walk, which only
// runs after validation passes. A fragment spread costs a level, which also ends a fragment
// cycle (another rule reports it, but all rules run together).
func tooBig(set ast.SelectionSet, depth int, visits *int) bool {
	if *visits--; *visits < 0 || depth < 0 {
		return true
	}
	for _, s := range set {
		switch s := s.(type) {
		case *ast.Field:
			if tooBig(s.SelectionSet, depth-1, visits) {
				return true
			}
		case *ast.InlineFragment:
			if tooBig(s.SelectionSet, depth, visits) {
				return true
			}
		case *ast.FragmentSpread:
			if s.Definition != nil && tooBig(s.Definition.SelectionSet, depth-1, visits) {
				return true
			}
		}
	}
	return false
}
