package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

// ListingRepository is what Catalog needs to keep the product list's denormalised columns
// current (docs/database-design.html §2.3). Each method takes at, the clock of the run, and
// skips (JobRun.Skipped) when another instance is already running the same job.
type ListingRepository interface {
	// RefreshListingPrices sets products.listing_price by the rule of GetPrices and drops the
	// cached product pages of the products it changed, after committing.
	RefreshListingPrices(ctx context.Context, at time.Time) (model.JobRun, error)
	// RefreshProductStats sets product_stats.sold_count (units sold in the 30 days before at).
	RefreshProductStats(ctx context.Context, at time.Time) (model.JobRun, error)
	// PublishStockChanges writes catalog.product_changed for the products whose stock moved since `since`.
	PublishStockChanges(ctx context.Context, since time.Time) (model.JobRun, error)
	// PublishAllItems writes catalog.product_changed for every product.
	PublishAllItems(ctx context.Context) (model.JobRun, error)
}

// RefreshListing runs both listing jobs once; the second runs even if the first fails.
// A flash sale starting or ending changes listing_price within one tick (docs/backend-steps.html B2.10).
func (c *Catalog) RefreshListing(ctx context.Context, log *slog.Logger) error {
	at := c.now()
	prices, perr := c.repos.Listing.RefreshListingPrices(ctx, at)
	if perr != nil {
		perr = fmt.Errorf("refresh listing prices: %w", perr)
	}
	if prices.Rows > 0 {
		log.Info("listing prices changed", "products", prices.Rows)
	}
	if prices.Unpriced > 0 {
		log.Warn("active products without an active SKU keep a stale listing price", "products", prices.Unpriced)
	}
	stats, serr := c.repos.Listing.RefreshProductStats(ctx, at)
	if serr != nil {
		serr = fmt.Errorf("refresh product stats: %w", serr)
	}
	if stats.Rows > 0 {
		log.Info("product stats changed", "products", stats.Rows)
	}
	return errors.Join(perr, serr)
}
