package main

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/tools/internal/slug"
)

const (
	warehouseKey = "HCM-01"
	receiptRef   = "seed-v1" // one purchase receipt for the whole seed: the ledger's once-key dedupes re-runs
)

// namespace makes the seed's UUIDs (v5, name-based) its own: same key, same id, every run.
var namespace = uuid.NewSHA1(uuid.NameSpaceURL, []byte("https://github.com/duc97/Baby-Home-E-commerce/seed/catalog"))

// seedID is the fixed UUID of one seeded row, e.g. seedID("product", "p1").
func seedID(kind, key string) string {
	return uuid.NewSHA1(namespace, []byte(kind+":"+key)).String()
}

// stock is a stable starting quantity per product (40..199). Not random-looking — FNV of keys
// that differ in one character steps almost linearly — which is fine for dev data.
func stock(key string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return 40 + int(h.Sum32()%160)
}

// seed writes the whole catalog in one transaction. Re-running it updates our own rows in place
// (ids are fixed) and leaves stock alone once received, so on_hand and the ledger stay in step.
func seed(ctx context.Context, conn *pgx.Conn, src sources, extras map[string]extra, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		warehouse := seedID("warehouse", warehouseKey)
		if _, err := tx.Exec(ctx, `
			INSERT INTO warehouses (id, code, name, province_code, is_default) VALUES ($1, $2, 'Kho Hồ Chí Minh', '79', true)
			ON CONFLICT (id) DO NOTHING`, warehouse, warehouseKey); err != nil {
			return fmt.Errorf("warehouse: %w", err)
		}
		origin := map[string]string{}
		for _, b := range src.Brands {
			origin[b.Key] = b.Origin
			if err := seedBrand(ctx, tx, b); err != nil {
				return err
			}
		}
		paths := map[string][]string{}
		for _, c := range src.Categories {
			paths[c.Key] = append(append([]string{}, paths[c.Parent]...), seedID("category", c.Key))
			if err := seedCategory(ctx, tx, c, paths[c.Key]); err != nil {
				return err
			}
		}
		for _, p := range src.Products {
			if err := seedProduct(ctx, tx, p, paths[p.Category], origin[p.Brand] == "VN", extras[p.Key]); err != nil {
				return fmt.Errorf("product %s: %w", p.Key, err)
			}
			if err := receiveStock(ctx, tx, warehouse, p, now); err != nil {
				return fmt.Errorf("product %s stock: %w", p.Key, err)
			}
		}
		return nil
	})
}

func seedBrand(ctx context.Context, tx pgx.Tx, b brand) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO brands (id, name, slug, origin_country) VALUES ($1, $2, $3, NULLIF($4, ''))
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, slug = EXCLUDED.slug, origin_country = EXCLUDED.origin_country`,
		seedID("brand", b.Key), b.Name, slug.Make(b.Name), b.Origin)
	if err != nil {
		return fmt.Errorf("brand %s: %w", b.Key, err)
	}
	return nil
}

func seedCategory(ctx context.Context, tx pgx.Tx, c category, path []string) error {
	id := path[len(path)-1]
	var parent *string
	if len(path) > 1 {
		parent = &path[len(path)-2]
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO categories (id, parent_id, path, sort_order) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET parent_id = EXCLUDED.parent_id, path = EXCLUDED.path, sort_order = EXCLUDED.sort_order`,
		id, parent, path, c.Sort); err != nil {
		return fmt.Errorf("category %s: %w", c.Key, err)
	}
	for locale, name := range translations(c.EN, c.VI) {
		if _, err := tx.Exec(ctx, `
			INSERT INTO category_translations (category_id, locale, name, slug) VALUES ($1, $2, $3, $4)
			ON CONFLICT (category_id, locale) DO UPDATE SET name = EXCLUDED.name, slug = EXCLUDED.slug`,
			id, locale, name, slug.Make(name)); err != nil {
			return fmt.Errorf("category %s %s: %w", c.Key, locale, err)
		}
	}
	return nil
}

func seedProduct(ctx context.Context, tx pgx.Tx, p product, categoryPath []string, vietnamese bool, ex extra) error {
	id := seedID("product", p.Key)
	ageMin, ageMax := p.ageRange()
	// The WHERE keeps version/updated_at untouched when nothing changed, so a re-run is a no-op.
	if _, err := tx.Exec(ctx, `
		INSERT INTO products (id, brand_id, category_id, category_path, status, audience, age_min_months, age_max_months,
		                      is_vietnamese, is_organic, is_bpa_free, promotion_restricted, listing_price)
		VALUES ($1, $2, $3, $4, 'ACTIVE', $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (id) DO UPDATE SET
		  brand_id = EXCLUDED.brand_id, category_id = EXCLUDED.category_id, category_path = EXCLUDED.category_path,
		  audience = EXCLUDED.audience, age_min_months = EXCLUDED.age_min_months, age_max_months = EXCLUDED.age_max_months,
		  is_vietnamese = EXCLUDED.is_vietnamese, is_organic = EXCLUDED.is_organic, is_bpa_free = EXCLUDED.is_bpa_free,
		  promotion_restricted = EXCLUDED.promotion_restricted, listing_price = EXCLUDED.listing_price,
		  version = products.version + 1, updated_at = now()
		WHERE (products.brand_id, products.category_id, products.category_path, products.audience, products.age_min_months,
		       products.age_max_months, products.is_vietnamese, products.is_organic, products.is_bpa_free,
		       products.promotion_restricted, products.listing_price)
		      IS DISTINCT FROM
		      (EXCLUDED.brand_id, EXCLUDED.category_id, EXCLUDED.category_path, EXCLUDED.audience, EXCLUDED.age_min_months,
		       EXCLUDED.age_max_months, EXCLUDED.is_vietnamese, EXCLUDED.is_organic, EXCLUDED.is_bpa_free,
		       EXCLUDED.promotion_restricted, EXCLUDED.listing_price)`,
		id, seedID("brand", p.Brand), categoryPath[len(categoryPath)-1], categoryPath, p.audience(), ageMin, ageMax,
		vietnamese, p.Organic, p.BPAFree, p.PromotionRestricted, p.Price); err != nil {
		return err
	}
	// Only the vi description comes from the crawl; an empty one keeps what is there, so seeding
	// without seed/crawled/ does not wipe descriptions seeded earlier.
	for locale, name := range translations(p.EN, p.VI) {
		desc := ""
		if locale == "vi" {
			desc = ex.Description
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO product_translations (product_id, locale, name, slug, description) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (product_id, locale) DO UPDATE SET name = EXCLUDED.name, slug = EXCLUDED.slug,
			  description = CASE WHEN EXCLUDED.description <> '' THEN EXCLUDED.description ELSE product_translations.description END`,
			id, locale, name, slug.Make(name), desc); err != nil {
			return fmt.Errorf("translation %s: %w", locale, err)
		}
	}
	if err := seedSku(ctx, tx, p); err != nil {
		return err
	}
	return seedImages(ctx, tx, p, ex.Files)
}

// seedSku writes the product's single SKU. Price changes made here bypass sku_price_history:
// this is dev data, there is no admin to attribute them to.
func seedSku(ctx context.Context, tx pgx.Tx, p product) error {
	sku := seedID("sku", p.Key)
	if _, err := tx.Exec(ctx, `
		INSERT INTO skus (id, product_id, sku_code, price, compare_at_price, weight_grams) VALUES ($1, $2, $3, $4, NULLIF($5, 0), $6)
		ON CONFLICT (id) DO UPDATE SET price = EXCLUDED.price, compare_at_price = EXCLUDED.compare_at_price,
		  weight_grams = EXCLUDED.weight_grams, updated_at = now()
		WHERE (skus.price, skus.compare_at_price, skus.weight_grams)
		      IS DISTINCT FROM (EXCLUDED.price, EXCLUDED.compare_at_price, EXCLUDED.weight_grams)`,
		sku, seedID("product", p.Key), "NB-"+strings.ToUpper(p.Key), p.Price, p.CompareAt, p.WeightG); err != nil {
		return fmt.Errorf("sku: %w", err)
	}
	// One SKU per product, so no variant label (sku_translations: empty when there is only one).
	for locale := range translations(p.EN, p.VI) {
		if _, err := tx.Exec(ctx, `
			INSERT INTO sku_translations (sku_id, locale, variant_label) VALUES ($1, $2, '')
			ON CONFLICT DO NOTHING`, sku, locale); err != nil {
			return fmt.Errorf("sku translation %s: %w", locale, err)
		}
	}
	return nil
}

// seedImages records the crawled images by storage key — the key they will have in object
// storage once it exists (backend-plan.html §12); the files themselves stay in seed/crawled/.
func seedImages(ctx context.Context, tx pgx.Tx, p product, files []string) error {
	alt, err := json.Marshal(translations(p.EN, p.VI))
	if err != nil {
		return err
	}
	for i, f := range files {
		key := "products/" + p.Key + "/" + filepath.Base(f)
		if _, err := tx.Exec(ctx, `
			INSERT INTO product_images (id, product_id, storage_key, sort_order, alt) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE SET storage_key = EXCLUDED.storage_key, sort_order = EXCLUDED.sort_order, alt = EXCLUDED.alt`,
			seedID("image", key), seedID("product", p.Key), key, i, alt); err != nil {
			return fmt.Errorf("image %s: %w", key, err)
		}
	}
	return nil
}

// receiveStock books the first delivery: the inventory row, one lot, and its PURCHASE_RECEIPT
// movement, together — only if the SKU has no stock row yet. Once stock exists, changing it is
// a business event (sale, adjustment) with its own movement, not something a re-seed overwrites.
func receiveStock(ctx context.Context, tx pgx.Tx, warehouse string, p product, now time.Time) error {
	sku, qty := seedID("sku", p.Key), stock(p.Key)
	tag, err := tx.Exec(ctx, `
		INSERT INTO inventory (warehouse_id, sku_id, on_hand) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		warehouse, sku, qty)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	var expires *time.Time
	if p.ShelfLifeMonths > 0 {
		d := now.UTC().Truncate(24*time.Hour).AddDate(0, p.ShelfLifeMonths, 0)
		expires = &d
	}
	lot := seedID("lot", p.Key)
	if _, err := tx.Exec(ctx, `
		INSERT INTO inventory_lots (id, warehouse_id, sku_id, lot_code, expires_on, received_at, on_hand)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		lot, warehouse, sku, "SEED-"+strings.ToUpper(p.Key), expires, now, qty); err != nil {
		return fmt.Errorf("lot: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO inventory_movements (id, warehouse_id, sku_id, lot_id, delta, reason, ref_id, note, created_at)
		VALUES ($1, $2, $3, $4, $5, 'PURCHASE_RECEIPT', $6, 'dev seed (backend-steps.html B2.2)', $7)`,
		seedID("movement", p.Key), warehouse, sku, lot, qty, seedID("receipt", receiptRef), now); err != nil {
		return fmt.Errorf("movement: %w", err)
	}
	return nil
}

// translations maps locale to text: en always (validate requires it), vi only when given.
// Dropping vi from sources.json later does not delete a vi row seeded earlier.
func translations(en, vi string) map[string]string {
	t := map[string]string{"en": en}
	if vi != "" {
		t["vi"] = vi
	}
	return t
}
