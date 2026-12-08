package main

import (
	"context"
	"embed"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	catalogmigrations "github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/migrations"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

func startDB(t *testing.T, name string, fs embed.FS) string {
	t.Helper()
	b, err := os.ReadFile(pgtest.Start(t, "../../../infra/postgres/init/02-service-databases.sh", name, fs).Path()) // the throwaway container's URL
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestSeedingTwiceChangesNothingTheSecondTime(t *testing.T) {
	dsn := startDB(t, "order", migrations.FS)
	sku := "00000000-0000-4000-8000-000000000001"
	for range 2 {
		if err := run(dsn, "", sku, sku, false); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	var v, g int
	if err := conn.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM vouchers), (SELECT count(*) FROM gift_rules)`).Scan(&v, &g); err != nil || v != 3 || g != 1 {
		t.Errorf("%d vouchers, %d gift rules, %v", v, g, err)
	}
}

// Four stocked SKUs, the ones that do not fit sorting first: 0 is in a product that takes no promotions, 1 has too little stock.
const catalogFixture = `
INSERT INTO brands (id, name, slug) VALUES ('00000000-0000-4000-8000-00000000b001', 'B', 'b');
INSERT INTO categories (id, path) VALUES ('00000000-0000-4000-8000-00000000c001', ARRAY['00000000-0000-4000-8000-00000000c001'::uuid]);
INSERT INTO warehouses (id, code, name, province_code, is_default) VALUES ('00000000-0000-4000-8000-00000000a001', 'W1', 'W', 'P1', true);
INSERT INTO products (id, brand_id, category_id, category_path, status, listing_price, promotion_restricted) SELECT p, '00000000-0000-4000-8000-00000000b001', '00000000-0000-4000-8000-00000000c001', ARRAY['00000000-0000-4000-8000-00000000c001'::uuid], 'ACTIVE', 100000, r
  FROM (VALUES ('00000000-0000-4000-8000-0000000000a1'::uuid, false), ('00000000-0000-4000-8000-0000000000a2'::uuid, true)) v(p, r);
INSERT INTO skus (id, product_id, sku_code, price, weight_grams) VALUES
  ('00000000-0000-4000-8000-000000000000', '00000000-0000-4000-8000-0000000000a2', 'S0', 100000, 100),
  ('00000000-0000-4000-8000-000000000001', '00000000-0000-4000-8000-0000000000a1', 'S1', 100000, 100),
  ('00000000-0000-4000-8000-000000000002', '00000000-0000-4000-8000-0000000000a1', 'S2', 100000, 100),
  ('00000000-0000-4000-8000-000000000003', '00000000-0000-4000-8000-0000000000a1', 'S3', 50000, 100);
INSERT INTO inventory (warehouse_id, sku_id, on_hand) VALUES
  ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-000000000000', 200),
  ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-000000000001', 149),
  ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-000000000002', 200),
  ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-000000000003', 200)`

func TestFlashSaleTermsAndPricesAreWrittenToBothDatabases(t *testing.T) {
	orderDSN, catalogDSN := startDB(t, "order", migrations.FS), startDB(t, "catalog", catalogmigrations.FS)
	ctx := context.Background()
	cat, err := pgx.Connect(ctx, catalogDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cat.Close(ctx) }()
	if _, err := cat.Exec(ctx, catalogFixture); err != nil {
		t.Fatal(err)
	}
	if err := run(orderDSN, catalogDSN, "", "", true); err != nil {
		t.Fatal(err)
	}
	ord, err := pgx.Connect(ctx, orderDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ord.Close(ctx) }()
	var items, quota int
	var skus, prices string
	if err := ord.QueryRow(ctx, `SELECT count(*), min(quota), string_agg(sku_id::text, ',' ORDER BY sku_id), string_agg(sale_price::text, ',' ORDER BY sku_id) FROM flash_sale_items`).Scan(&items, &quota, &skus, &prices); err != nil {
		t.Fatal(err)
	}
	if items != 2 || quota != 100 || !strings.HasPrefix(skus, "00000000-0000-4000-8000-000000000002,") || !strings.HasSuffix(skus, "000000000003") || prices != "50000,25000" {
		t.Errorf("items %d, quota %d, skus %s, prices %s: want SKUs 2 and 3 at half price (0 takes no promotions, 1 has too little stock)", items, quota, skus, prices)
	}
	var schedules int
	if err := cat.QueryRow(ctx, `SELECT count(*) FROM sku_price_schedules s JOIN skus k ON k.id = s.sku_id WHERE s.source = 'FLASH_SALE' AND s.source_ref IS NOT NULL AND s.price = k.price / 2`).Scan(&schedules); err != nil || schedules != 2 {
		t.Errorf("%d schedules, %v", schedules, err)
	}
	if err := run(orderDSN, catalogDSN, "", "", true); err == nil { // both SKUs are still on sale: nothing left to pick
		t.Error("a second sale on SKUs that are already on sale was started")
	}
}
