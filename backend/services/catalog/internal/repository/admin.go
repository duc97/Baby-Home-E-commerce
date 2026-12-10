package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository/sqlcdb"
)

// lockProductSlugs serialises every transaction that writes a product slug: "this slug is free" must
// hold until the writer commits, whichever locale or product. It is taken first, before the product's
// row lock, and never together with the listing jobs' keys (listing.go).
const lockProductSlugs int64 = 2026102003

// slugCache drops the cached copies of what a write changed (CachedProducts).
type slugCache interface {
	Invalidate(ctx context.Context, ids []string)
	InvalidateSlugs(ctx context.Context, slugs []string)
}

// Admin implements service.AdminRepository.
type Admin struct {
	pool  *pgxpool.Pool
	q     *sqlcdb.Queries
	cache slugCache
}

// NewAdmin uses the pool; after each commit cache is told what to forget.
func NewAdmin(pool *pgxpool.Pool, cache slugCache) *Admin {
	return &Admin{pool: pool, q: sqlcdb.New(pool), cache: cache}
}

// errNoChange ends a write transaction that found nothing to change: it rolls back, bump included.
var errNoChange = errors.New("nothing to change")

func newID() string { return uuid.Must(uuid.NewV7()).String() }

// write runs fn in one transaction for the product pid, then drops its cached pages and returns
// it. lock: fn writes a slug, so the slug lock is taken first. drop: every slug the product answers to, old
// ones included, is dropped from the cache after the commit (a slug change, or a status change).
func (r *Admin) write(ctx context.Context, actor uuid.UUID, pid string, lock, drop bool, fn func(tx pgx.Tx, q *sqlcdb.Queries) error) (model.AdminProduct, error) {
	if actor == uuid.Nil { // only the staff token's account acts here; checked before the database is touched
		return model.AdminProduct{}, model.ErrUnauthenticated
	}
	var answers []string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) (err error) {
		q := r.q.WithTx(tx)
		if lock {
			if err = q.AdvisoryXactLock(ctx, lockProductSlugs); err != nil {
				return fmt.Errorf("lock slugs: %w", err)
			}
		}
		if err = fn(tx, q); err != nil {
			return err
		}
		if err = publishItems(ctx, q, tx, []string{pid}); err != nil {
			return err
		}
		if !drop {
			return nil
		}
		answers, err = q.ListProductSlugs(ctx, pid)
		return err
	})
	if errors.Is(err, errNoChange) { // rolled back: no bump, no audit row, nothing to forget
		return r.GetAdminProduct(ctx, pid)
	}
	if err != nil {
		return model.AdminProduct{}, writeError(err)
	}
	r.cache.Invalidate(ctx, []string{pid})
	if drop {
		r.cache.InvalidateSlugs(ctx, answers)
	}
	return r.GetAdminProduct(ctx, pid)
}

// writeError maps what Postgres refuses to the admin's reasons.
func writeError(err error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	switch {
	case pe.Code == "23505" && (pe.ConstraintName == "product_translations_locale_slug_key" || pe.ConstraintName == "product_slug_history_pkey"):
		return model.ErrSlugTaken
	case pe.Code == "23505" && pe.ConstraintName == "skus_sku_code_key":
		return model.ErrSkuCodeTaken
	case pe.Code == "23505" && pe.ConstraintName == "skus_barcode_key":
		return model.ErrBarcodeTaken
	case pe.Code == "23P01" && pe.TableName == "sku_price_schedules": // EXCLUDE: a period overlapping another's
		return model.ErrScheduleOverlap
	case pe.Code == pgDeadlock || pe.Code == pgSerialization: // the call can be sent again (40001 only at an isolation above Read Committed)
		return fmt.Errorf("%w: %w", model.ErrRetryable, err)
	case pe.Code == "23503" || pe.Code == "23514": // a brand or category that does not exist, a CHECK
		return fmt.Errorf("%w: %s", model.ErrInvalidArgument, pe.ConstraintName)
	}
	return err
}

// bump is the start of every write after the create: it locks the product, checks the version the
// admin read and bumps it, in one statement. It returns the product's columns as they were.
func bump(ctx context.Context, q *sqlcdb.Queries, pid string, version int32) (sqlcdb.BumpProductVersionRow, error) {
	row, err := q.BumpProductVersion(ctx, sqlcdb.BumpProductVersionParams{ID: pid, Version: version})
	if !errors.Is(err, pgx.ErrNoRows) {
		return row, err
	}
	if ok, err := q.ProductExists(ctx, pid); err != nil {
		return row, err
	} else if !ok {
		return row, model.ErrNotFound
	}
	return row, model.ErrVersionConflict
}

// record appends the audit row in the write's transaction: ids, enums and business fields, the changed ones only.
func record(ctx context.Context, tx pgx.Tx, actor uuid.UUID, action, entity, id string, before, after map[string]any) error {
	e := audit.Entry{Actor: actor, Action: action, EntityType: entity, EntityID: id}
	var err error
	if len(before) > 0 {
		if e.Before, err = json.Marshal(before); err != nil {
			return err
		}
	}
	if e.After, err = json.Marshal(after); err != nil {
		return err
	}
	return audit.Append(ctx, tx, e)
}

// diff notes a column in before/after when v is given and differs from old.
func diff[T comparable](before, after map[string]any, col string, old T, v *T) {
	if v != nil && *v != old {
		before[col], after[col] = old, *v
	}
}

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// refreshListing recomputes listing_price of the product in the write's transaction. It never takes the
// job's advisory lock (a writer holds the product's row lock, the job takes its lock first), so a
// job that read the product earlier may write an older price back; the next run, within a minute, corrects it.
func refreshListing(ctx context.Context, q *sqlcdb.Queries, pid string) error {
	return refreshListings(ctx, q, []string{pid})
}

func refreshListings(ctx context.Context, q *sqlcdb.Queries, pids []string) error {
	if _, err := q.RefreshListingPrices(ctx, sqlcdb.RefreshListingPricesParams{At: time.Now(), ProductIds: pids}); err != nil {
		return fmt.Errorf("refresh listing price: %w", err)
	}
	return nil
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", model.ErrInvalidArgument, fmt.Sprintf(format, a...))
}

// insertTranslation writes a locale's text and refuses a slug another product holds or that came out empty.
func insertTranslation(ctx context.Context, q *sqlcdb.Queries, pid string, l model.Locale, t model.TranslationInput) (string, error) {
	if t.Name == nil {
		return "", bad("a new %s translation needs a name", l)
	}
	slug, err := q.InsertTranslation(ctx, sqlcdb.InsertTranslationParams{ProductID: pid, Locale: string(l), Name: *t.Name, Slug: t.Slug, Description: deref(t.Description)})
	if err != nil {
		return "", err
	}
	return slug, checkSlug(ctx, q, pid, slug)
}

func checkSlug(ctx context.Context, q *sqlcdb.Queries, pid, slug string) error {
	if slug == "" {
		return model.ErrSlugRequired
	}
	taken, err := q.SlugTakenByOther(ctx, sqlcdb.SlugTakenByOtherParams{Slug: slug, ProductID: pid})
	if err != nil {
		return err
	}
	if taken {
		return model.ErrSlugTaken
	}
	return nil
}

// CreateProduct implements service.AdminRepository.
func (r *Admin) CreateProduct(ctx context.Context, actor uuid.UUID, p model.NewProduct) (model.AdminProduct, error) {
	pid := newID()
	return r.write(ctx, actor, pid, true, true, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		f := p.Fields
		n, err := q.InsertProduct(ctx, sqlcdb.InsertProductParams{
			ID: pid, BrandID: *f.BrandID, CategoryID: *f.CategoryID, Audience: *f.Audience, AgeMinMonths: *f.AgeMin, AgeMaxMonths: *f.AgeMax,
			IsVietnamese: deref(f.IsVietnamese), IsOrganic: deref(f.IsOrganic), IsBpaFree: deref(f.IsBpaFree),
			PromotionRestricted: deref(f.PromotionRestricted), Attributes: f.Attributes,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return bad("unknown category")
		}
		slugs := map[string]string{}
		for _, l := range model.SupportedLocales() {
			if t, ok := p.Translations[l]; ok {
				if slugs[string(l)], err = insertTranslation(ctx, q, pid, l, t); err != nil {
					return err
				}
			}
		}
		skus, err := insertAxes(ctx, q, pid, p)
		if err != nil {
			return err
		}
		ids := make([]string, len(skus))
		for i, s := range skus {
			ids[i] = s.id
		}
		return record(ctx, tx, actor, "product.create", "product", pid, nil,
			map[string]any{"brand_id": *f.BrandID, "category_id": *f.CategoryID, "status": model.ProductDraft, "slugs": slugs, "skus": ids})
	})
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// writesSlug is true when an update may write a slug: a given one, or a name (which makes a new translation's).
func writesSlug(tr map[model.Locale]model.TranslationInput) bool {
	for _, t := range tr {
		if t.Slug != nil || t.Name != nil {
			return true
		}
	}
	return false
}

// UpdateProduct implements service.AdminRepository.
func (r *Admin) UpdateProduct(ctx context.Context, actor uuid.UUID, pid string, version int32, f model.ProductFields, tr map[model.Locale]model.TranslationInput) (model.AdminProduct, error) {
	writes := writesSlug(tr)
	return r.write(ctx, actor, pid, writes, writes, func(tx pgx.Tx, q *sqlcdb.Queries) error {
		old, err := bump(ctx, q, pid, version)
		if err != nil {
			return err
		}
		before, after := map[string]any{}, map[string]any{}
		diff(before, after, "brand_id", old.BrandID, f.BrandID)
		diff(before, after, "category_id", old.CategoryID, f.CategoryID)
		diff(before, after, "audience", old.Audience, f.Audience)
		diff(before, after, "age_min_months", int32(old.AgeMinMonths), f.AgeMin)
		diff(before, after, "age_max_months", int32(old.AgeMaxMonths), f.AgeMax)
		diff(before, after, "is_vietnamese", old.IsVietnamese, f.IsVietnamese)
		diff(before, after, "is_organic", old.IsOrganic, f.IsOrganic)
		diff(before, after, "is_bpa_free", old.IsBpaFree, f.IsBpaFree)
		diff(before, after, "promotion_restricted", old.PromotionRestricted, f.PromotionRestricted)
		if f.Attributes != nil && !sameJSON(old.Attributes, f.Attributes) {
			before["attributes"], after["attributes"] = json.RawMessage(old.Attributes), json.RawMessage(f.Attributes)
		}
		if len(after) == 0 && len(tr) == 0 {
			return errNoChange
		}
		n, err := q.UpdateProduct(ctx, sqlcdb.UpdateProductParams{
			ID: pid, BrandID: f.BrandID, CategoryID: f.CategoryID, Audience: f.Audience, AgeMinMonths: f.AgeMin, AgeMaxMonths: f.AgeMax,
			IsVietnamese: f.IsVietnamese, IsOrganic: f.IsOrganic, IsBpaFree: f.IsBpaFree, PromotionRestricted: f.PromotionRestricted, Attributes: f.Attributes,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return bad("unknown category")
		}
		if _, ok := after["promotion_restricted"]; ok { // schedules count toward listing_price only while it is false
			if err := restrictionHolds(ctx, q, pid, *f.PromotionRestricted); err != nil {
				return err
			}
			if err := refreshListing(ctx, q, pid); err != nil {
				return err
			}
		}
		for _, l := range model.SupportedLocales() {
			if t, ok := tr[l]; ok {
				if err := updateTranslation(ctx, q, pid, l, t, before, after); err != nil {
					return err
				}
			}
		}
		return record(ctx, tx, actor, "product.update", "product", pid, before, after)
	})
}

// restrictionHolds refuses a flag change that would leave a promotion on a restricted product: a schedule
// still open, or a combo of an unrestricted product that sells a restricted product's SKU.
func restrictionHolds(ctx context.Context, q *sqlcdb.Queries, pid string, restricted bool) error {
	if restricted {
		if n, err := q.CountOpenSchedules(ctx, sqlcdb.CountOpenSchedulesParams{ProductID: pid, At: time.Now()}); err != nil {
			return err
		} else if n > 0 {
			return model.ErrActiveSchedules
		}
	}
	if n, err := q.CountBundleRestrictionGaps(ctx, pid); err != nil {
		return err
	} else if n > 0 {
		return model.ErrBundleRestricted
	}
	return nil
}

// updateTranslation changes a locale's text, or creates it. A new slug sends the old one to the history
// (and takes itself out of it, if it was one of this product's own).
func updateTranslation(ctx context.Context, q *sqlcdb.Queries, pid string, l model.Locale, t model.TranslationInput, before, after map[string]any) error {
	old, err := q.GetTranslation(ctx, sqlcdb.GetTranslationParams{ProductID: pid, Locale: string(l)})
	key := "translations." + string(l)
	if errors.Is(err, pgx.ErrNoRows) {
		slug, err := insertTranslation(ctx, q, pid, l, t)
		if err != nil {
			return err
		}
		after[key] = map[string]any{"name": *t.Name, "slug": slug}
		return nil
	}
	if err != nil {
		return err
	}
	b, a := map[string]any{}, map[string]any{}
	diff(b, a, "name", old.Name, t.Name)
	if t.Slug != nil && *t.Slug != old.Slug {
		if err := checkSlug(ctx, q, pid, *t.Slug); err != nil {
			return err
		}
		if err := q.DeleteSlugHistory(ctx, sqlcdb.DeleteSlugHistoryParams{Locale: string(l), OldSlug: *t.Slug, ProductID: pid}); err != nil {
			return err
		}
		if err := q.InsertSlugHistory(ctx, sqlcdb.InsertSlugHistoryParams{Locale: string(l), OldSlug: old.Slug, ProductID: pid}); err != nil {
			return err
		}
		b["slug"], a["slug"] = old.Slug, *t.Slug
	}
	if t.Description != nil && *t.Description != old.Description {
		a["description_changed"] = true
	}
	if len(a) > 0 {
		before[key], after[key] = b, a
	}
	return q.UpdateTranslation(ctx, sqlcdb.UpdateTranslationParams{ProductID: pid, Locale: string(l), Name: t.Name, Slug: t.Slug, Description: t.Description})
}

// allowedTransitions: a product is published from DRAFT, withdrawn to ARCHIVED or back to DRAFT, and an
// ARCHIVED one goes back to DRAFT before it can be published again.
var allowedTransitions = map[model.ProductStatus][]model.ProductStatus{
	model.ProductDraft:    {model.ProductActive},
	model.ProductActive:   {model.ProductArchived, model.ProductDraft},
	model.ProductArchived: {model.ProductDraft},
}

// SetProductStatus implements service.AdminRepository.
func (r *Admin) SetProductStatus(ctx context.Context, actor uuid.UUID, pid string, version int32, to model.ProductStatus) (model.AdminProduct, error) {
	return r.write(ctx, actor, pid, false, true, func(tx pgx.Tx, q *sqlcdb.Queries) error { // no slug is written: no slug lock
		old, err := bump(ctx, q, pid, version)
		if err != nil {
			return err
		}
		from := model.ProductStatus(old.Status)
		if !slices.Contains(allowedTransitions[from], to) {
			return model.ErrInvalidTransition
		}
		if to != model.ProductActive { // its SKUs stop selling: no active combo may rely on them
			if n, err := q.CountActiveBundlesUsingProduct(ctx, pid); err != nil {
				return err
			} else if n > 0 {
				return model.ErrInUseByBundle
			}
		} else {
			st, err := q.ActivationState(ctx, pid)
			if err != nil {
				return err
			}
			if !st.HasEn || st.ActiveSkus == 0 {
				return model.ErrActivationRequirements
			}
			if err := refreshListing(ctx, q, pid); err != nil { // products_active_priced_check needs the price first
				return err
			}
		}
		if err := q.SetProductStatus(ctx, sqlcdb.SetProductStatusParams{ID: pid, Status: string(to)}); err != nil {
			return err
		}
		return record(ctx, tx, actor, "product.status", "product", pid, map[string]any{"status": from}, map[string]any{"status": to})
	})
}
