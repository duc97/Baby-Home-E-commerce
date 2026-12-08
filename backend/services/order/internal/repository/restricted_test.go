package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

// The database itself refuses a promotion on a promotion_restricted line, whatever the service does.
func TestARestrictedLineCannotCarryAPromotion(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "order", migrations.FS), postgres.Options{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	orderID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO orders (id, order_number, status, payment_method, subtotal, total, locale, anonymized_at)
		VALUES ($1, 'NB-R', 'PENDING_PAYMENT', 'COD', 1000, 1000, 'vi', now())`, orderID); err != nil {
		t.Fatal(err)
	}
	line := func(extra string, total int) error {
		_, err := pool.Exec(ctx, `INSERT INTO order_items (order_id, line_no, sku_id, product_id, product_name, sku_code, unit_price, qty, line_total, promotion_restricted`+extra+`)
			VALUES ($1, 1, gen_random_uuid(), gen_random_uuid(), 'n', 'c', 1000, 1, $2, true`+valuesOf(extra)+`)`, orderID, total)
		return err
	}
	for extra, total := range map[string]int{
		", flash_sale_id":         1000,
		", line_voucher_discount": 999,
		", line_points_discount":  999,
		", line_promo_discount":   999,
	} {
		if line(extra, total) == nil {
			t.Errorf("the database took a restricted line with %s", extra[2:])
		}
	}
	if err := line("", 1000); err != nil {
		t.Errorf("a restricted line with no promotion was refused: %v", err)
	}
}

// valuesOf is the value of the one extra column: a uuid for the flash sale, 1 for an amount.
func valuesOf(extra string) string {
	switch extra {
	case "":
		return ""
	case ", flash_sale_id":
		return ", gen_random_uuid()"
	}
	return ", 1"
}
