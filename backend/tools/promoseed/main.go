// Command promoseed loads a few vouchers into order's dev database, and a gift rule when given two catalog SKU ids
// (the SKUs live in another database). Deterministic and safe to repeat: rows are keyed by code and by id, and an
// existing one is left alone. Until the admin API exists (B6.6b) this is how a dev stack gets promotions.
//
// With -flash it also starts a flash sale for the load test (B11.2, infra/scripts/loadtest.sh flashsale): two catalog SKUs with
// enough stock, each at half price, quota 100 and 2 per shopper, for 10 minutes, written to order's database (terms) and catalog's
// (the displayed price). It prints KEY=value lines. The staff API is the production path; a load test cannot sign an admin in.
//
// Dev only — it refuses any database that is not on this machine:
//
//	ORDER_SEED_DATABASE_URL=postgres://order_app:dev_only@127.0.0.1:5432/order?sslmode=disable \
//	  go run ./tools/promoseed [-trigger-sku <uuid> -gift-sku <uuid>]
//	ORDER_SEED_DATABASE_URL=... CATALOG_SEED_DATABASE_URL=postgres://catalog_app:dev_only@127.0.0.1:5432/catalog?sslmode=disable \
//	  go run ./tools/promoseed -flash
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/tools/internal/devdb"
)

// The codes follow the rule of the checkout's door: upper case, 4-32 of A-Z, 0-9 and -.
const vouchers = `INSERT INTO vouchers (id, code, kind, value, max_discount, min_order_total, starts_at, ends_at, per_user_limit, is_public) VALUES
  ('00000000-0000-4000-8000-0000000b0001', 'NHABE50',  'FIXED',   50000, NULL,   300000, now(), now() + interval '90 days', 1, true),
  ('00000000-0000-4000-8000-0000000b0002', 'GIAM10',   'PERCENT', 1000,  100000, 0,      now(), now() + interval '90 days', 3, true),
  ('00000000-0000-4000-8000-0000000b0003', 'MAMA-VIP', 'FIXED',   30000, NULL,   0,      now(), now() + interval '90 days', 1, false)
ON CONFLICT (code) DO NOTHING`

const gift = `INSERT INTO gift_rules (id, name, trigger_sku_id, gift_sku_id, gift_qty, starts_at, ends_at)
VALUES ('00000000-0000-4000-8000-0000000c0001', 'Tặng khăn khi mua sữa', $1, $2, 1, now(), now() + interval '90 days') ON CONFLICT (id) DO NOTHING`

// Two SKUs that can be sold in a flash sale: active, not a combo, in an active product that takes promotions, priced for a
// half-price sale of at least 1,000, with more stock than the quota (so selling out is the quota's doing) and no price
// schedule still running (catalog forbids overlapping ones).
const flashSkus = `SELECT s.id, s.price, i.free FROM skus s
  JOIN products p ON p.id = s.product_id
  JOIN (SELECT sku_id, sum(on_hand - reserved) AS free FROM inventory GROUP BY sku_id) i ON i.sku_id = s.id
 WHERE s.is_active AND NOT s.is_bundle AND p.status = 'ACTIVE' AND NOT p.promotion_restricted AND s.price >= 2000
   AND i.free >= 150
   AND NOT EXISTS (SELECT 1 FROM sku_price_schedules c WHERE c.sku_id = s.id AND c.ends_at > now())
 ORDER BY s.id LIMIT 2`

func main() {
	flash := flag.Bool("flash", false, "also start a flash sale on two catalog SKUs (needs CATALOG_SEED_DATABASE_URL)")
	trigger := flag.String("trigger-sku", "", "catalog SKU id that triggers a gift rule")
	giftSku := flag.String("gift-sku", "", "catalog SKU id given by the rule")
	flag.Parse()
	catalog := ""
	if *flash {
		catalog = os.Getenv("CATALOG_SEED_DATABASE_URL")
	}
	if err := run(os.Getenv("ORDER_SEED_DATABASE_URL"), catalog, *trigger, *giftSku, *flash); err != nil {
		fmt.Fprintln(os.Stderr, "promoseed:", err)
		os.Exit(1)
	}
}

func run(dsn, catalogDSN, trigger, giftSku string, flash bool) error {
	if dsn == "" {
		return fmt.Errorf("set ORDER_SEED_DATABASE_URL (a postgres:// URL to the local dev database)")
	}
	if !devdb.IsLocalDSN(dsn) {
		return fmt.Errorf("refusing a database that is not on this machine: seed data never goes past dev")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, vouchers); err != nil {
		return err
	}
	if trigger != "" && giftSku != "" {
		if _, err := conn.Exec(ctx, gift, trigger, giftSku); err != nil {
			return err
		}
	}
	fmt.Println("seeded 3 vouchers (NHABE50, GIAM10, MAMA-VIP: private, assign it to a user to use it)")
	if !flash {
		return nil
	}
	if !devdb.IsLocalDSN(catalogDSN) { // also refuses an empty one
		return fmt.Errorf("-flash needs CATALOG_SEED_DATABASE_URL pointing at the local dev database")
	}
	cat, err := pgx.Connect(ctx, catalogDSN)
	if err != nil {
		return err
	}
	defer func() { _ = cat.Close(ctx) }()
	return flashSale(ctx, conn, cat)
}

// flashSale writes the terms in order's database inside a transaction that only commits once catalog has the schedules.
func flashSale(ctx context.Context, order, catalog *pgx.Conn) error {
	rows, err := catalog.Query(ctx, flashSkus)
	if err != nil {
		return err
	}
	type sku struct {
		id           string
		price, stock int64
	}
	skus, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s sku, err error) { return s, r.Scan(&s.id, &s.price, &s.stock) })
	if err != nil {
		return err
	}
	if len(skus) < 2 {
		return fmt.Errorf("need two SKUs with at least 150 in stock and no running price schedule, found %d: receive stock or wait for the last sale to end", len(skus))
	}
	tx, err := order.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var sale string
	if err := tx.QueryRow(ctx, `INSERT INTO flash_sales (id, name, starts_at, ends_at) VALUES (gen_random_uuid(), 'load test', now(), now() + interval '10 minutes') RETURNING id`).Scan(&sale); err != nil {
		return err
	}
	for i, k := range skus {
		if _, err := tx.Exec(ctx, `INSERT INTO flash_sale_items (flash_sale_id, sku_id, sale_price, quota, per_user_limit) VALUES ($1, $2, $3, 100, 2)`, sale, k.id, k.price/2); err != nil {
			return err
		}
		if _, err := catalog.Exec(ctx, `INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source, source_ref) VALUES (gen_random_uuid(), $1, $2, now(), now() + interval '10 minutes', 'FLASH_SALE', $3)`, k.id, k.price/2, sale); err != nil {
			return err
		}
		fmt.Printf("SKU%d=%s\nSKU%d_SALE_PRICE=%d\nSKU%d_REGULAR_PRICE=%d\nSKU%d_STOCK=%d\n", i+1, k.id, i+1, k.price/2, i+1, k.price, i+1, k.stock)
	}
	fmt.Printf("SALE_ID=%s\n", sale)
	return tx.Commit(ctx)
}
