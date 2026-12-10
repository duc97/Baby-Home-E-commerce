// Package graph is the gateway's GraphQL layer: the schema (schema/*.graphqls), the code
// gqlgen generates from it (backend/scripts/gqlgen.sh) and the resolvers written by hand.
package graph

import (
	"context"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// Catalog is what the resolvers need from the catalog service — declared here, by its
// consumer; internal/catalog implements it. Errors are the model's sentinels (ErrNotFound...).
type Catalog interface {
	ProductBySlug(ctx context.Context, slug string, l model.Locale) (*model.Product, error)
	// Products pages active products; facets asks for the price buckets too.
	Products(ctx context.Context, l model.Locale, categoryID string, first int, after string, sort model.ProductSort, filter *model.ProductFilter, facets bool) (*model.ProductConnection, error)
	Categories(ctx context.Context, l model.Locale) ([]*model.Category, error)
	// SearchProducts returns at most 24 products matching query (already validated), best first.
	SearchProducts(ctx context.Context, l model.Locale, query string) ([]*model.Product, error)
	// RatingSummary is nil while no product has been rated.
	RatingSummary(ctx context.Context) (*model.RatingSummary, error)
	// The batch reads behind the DataLoaders: at most maxBatch ids, unknown or inactive ones
	// absent from the map. A product comes with the slugs and SKUs a list leaves nil.
	ProductsByIDs(ctx context.Context, ids []string, l model.Locale) (map[string]*model.Product, error)
	CategoriesByIDs(ctx context.Context, ids []string, l model.Locale) (map[string]*model.Category, error)
	// ProductRatings is the rating per product (at most maxBatch ids); a product never rated is absent.
	ProductRatings(ctx context.Context, ids []string) (map[string]*model.RatingSummary, error)
	// ProductImages is the storage keys of the images per product (at most maxBatch ids), first one first; a product with none is absent.
	ProductImages(ctx context.Context, ids []string) (map[string][]string, error)
	// ProductReviews is a page of the product's published reviews, newest first; first is 1-50.
	ProductReviews(ctx context.Context, productID string, first int, after string) (*model.ReviewConnection, error)
	// PricesBySkuIDs is the price to charge now per SKU (at most maxBatch ids; unknown ones absent).
	PricesBySkuIDs(ctx context.Context, ids []string) (map[string]*model.SkuPrice, error)
}

// Users is what the resolvers need from the user service, declared here by its consumer;
// internal/user implements it. None takes a user id: the client forwards the verified access
// token of the request in ctx, and user acts for that shopper only. Errors are the model's sentinels.
type Users interface {
	// Profile is the Viewer without its ID.
	Profile(ctx context.Context) (*model.Viewer, error)
	AddChild(ctx context.Context, in model.ChildInput) (*model.Child, error)
	UpdateChild(ctx context.Context, id string, in model.ChildInput) (*model.Child, error)
	RemoveChild(ctx context.Context, id string) error
	AddAddress(ctx context.Context, in model.AddressInput) (*model.Address, error)
	UpdateAddress(ctx context.Context, id string, in model.AddressInput) (*model.Address, error)
	RemoveAddress(ctx context.Context, id string) error
	SetDefaultAddress(ctx context.Context, id string) (*model.Address, error)
	UpdateNotificationPreferences(ctx context.Context, prefs []*model.NotificationPreferenceInput) ([]*model.NotificationPreference, error)
	SetConsent(ctx context.Context, purpose model.ConsentPurpose, granted bool, policyVersion string) (*model.SetConsentPayload, error)
	// RequestAccountDeletionOtp sends a code to the shopper's own phone and returns the request id.
	RequestAccountDeletionOtp(ctx context.Context) (requestID string, err error)
	DeleteAccount(ctx context.Context, requestID, otp string) error
	Provinces(ctx context.Context) ([]*model.Division, error)
	Wards(ctx context.Context, provinceCode string) ([]*model.Division, error)
}

// Carts is what the resolvers need from the cart service, declared here by its consumer;
// internal/cart implements it. Like Users, none takes a user id: the client forwards the verified
// access token. A refusal the shopper can act on is a payload with userErrors, not an error.
type Carts interface {
	Cart(ctx context.Context) (*model.Cart, error)
	AddItem(ctx context.Context, skuID string, qty int, expectedPrice int64) (*model.CartPayload, error)
	SetItemQty(ctx context.Context, skuID string, qty int, expectedPrice int64) (*model.CartPayload, error)
	RemoveItem(ctx context.Context, skuID string) (*model.CartPayload, error)
	MergeCart(ctx context.Context, guestCartID string, lines []*model.GuestCartLineInput) (*model.MergeCartPayload, error)
	// Wishlist is the favourite product ids, newest first; the other two answer model.ErrNotFound / ErrLimitReached.
	Wishlist(ctx context.Context) ([]string, error)
	AddWishlist(ctx context.Context, productID string) error
	RemoveWishlist(ctx context.Context, productID string) error
}

// Orders is what the resolvers need from the order service, declared here by its consumer;
// internal/order implements it. Like Carts, it takes no user id: the client forwards the verified
// access token. A refusal the shopper can act on is a payload with userErrors, not an error.
type Orders interface {
	// CreateOrder places the order once per key (the Idempotency-Key header).
	CreateOrder(ctx context.Context, key string, in model.CreateOrderInput) (*model.CreateOrderPayload, error)
	// MyOrder is nil, with no error, when the shopper has no order with this id; first is 1-50.
	MyOrder(ctx context.Context, id string) (*model.Order, error)
	MyOrders(ctx context.Context, first int, after string) (*model.OrderConnection, error)
	MyLoyalty(ctx context.Context) (*model.Loyalty, error)
}

// Reviews is what the resolvers need to write a review, declared here by its consumer; internal/catalog implements it.
// It takes no user id: the client forwards the verified access token. A refusal the shopper can act on is a payload with userErrors.
type Reviews interface {
	CreateReview(ctx context.Context, in model.CreateReviewInput) (*model.CreateReviewPayload, error)
}

// Content is what the resolvers need from the content service, declared here by its consumer; internal/content implements it.
type Content interface {
	// ArticleBySlug is the published article a slug (current, renamed or of another language) points to, or model.ErrNotFound.
	ArticleBySlug(ctx context.Context, slug string, l model.Locale) (*model.Article, error)
	// Articles is a page of the newest published articles; first is 1-50.
	Articles(ctx context.Context, l model.Locale, first int, after string) (*model.ArticleConnection, error)
}

// Flags answers feature flags (kill switches), declared here by its consumer; go-common/flags
// implements it. def is the answer while the flag is unknown, so a dead flag server changes nothing.
type Flags interface {
	Enabled(ctx context.Context, name string, def bool) bool
}

// Resolver holds the dependencies of the resolvers.
type Resolver struct {
	// MediaBaseURL is where the image files are served: an image's URL is this plus "/" plus its storage key.
	MediaBaseURL string
	Catalog      Catalog
	Users        Users
	Carts        Carts
	Orders       Orders
	Reviews      Reviews
	Content      Content
	Flags        Flags
}

// maxFirst is the largest page a client may ask for; catalog would also refuse more.
const maxFirst = 100

// maxReviews is the largest page of reviews a client may ask for (catalog refuses more too).
const maxReviews = 50

// maxArticles is the largest page of articles a client may ask for (content refuses more too).
const maxArticles = 50

// maxOrders is the largest page of orders a client may ask for (order refuses more too).
const maxOrders = 50

// Search query length in characters, the same bounds catalog enforces.
const (
	minQueryLen = 1
	maxQueryLen = 100
)

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// detail returns a listed product's slugs and SKUs through the batching loader. A product
// catalog no longer returns (hidden since it was listed) has none: an error would null the
// whole list, since every field above it is non-null.
func detail(ctx context.Context, obj *model.Product) (*model.Product, error) {
	p, err := loadersFrom(ctx).product.Load(ctx, key{obj.ID, obj.RequestedLocale})
	if err != nil {
		return &model.Product{}, err
	}
	if p == nil {
		return &model.Product{Slugs: []*model.LocalizedSlug{}, Skus: []*model.Sku{}}, nil
	}
	return p, nil
}
