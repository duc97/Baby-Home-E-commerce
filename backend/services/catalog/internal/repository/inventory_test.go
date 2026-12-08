package repository_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

const vnToday = "(now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date"

// noExpiry marks a lot without an expiry date; other values are days from today (Vietnam date).
const noExpiry = math.MinInt

type lotSpec struct {
	code   string
	days   int
	onHand int
}

type invFx struct {
	t         *testing.T
	admin     *pgxpool.Pool // owner: fixtures and direct reads
	dsn       string
	inv       *repository.Inventory // as catalog_app, like production
	product   string
	warehouse string
}

// newInvFx starts a real Postgres with catalog's schema; the code under test connects as
// catalog_app, which — like in the migrations — cannot UPDATE or DELETE inventory_movements.
func newInvFx(t *testing.T) *invFx {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithDatabase("catalog"),
		tcpostgres.WithInitScripts("../../schema/00_shared.sql", "../../schema/01_catalog.sql"), tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	f := &invFx{t: t, admin: admin, dsn: dsn, product: uuid.NewString(), warehouse: uuid.NewString()}
	brand, cat := uuid.NewString(), uuid.NewString()
	f.exec(`CREATE ROLE catalog_app LOGIN PASSWORD 'x';
		GRANT ALL ON ALL TABLES IN SCHEMA public TO catalog_app;
		REVOKE UPDATE, DELETE ON inventory_movements FROM catalog_app`)
	f.exec(`INSERT INTO warehouses (id, code, name, province_code, is_default) VALUES ($1, 'HN-01', 'W', '01', true)`, f.warehouse)
	f.exec(`INSERT INTO brands (id, name, slug) VALUES ($1, 'B', 'b')`, brand)
	f.exec(`INSERT INTO categories (id, path) VALUES ($1, ARRAY[$1]::uuid[])`, cat)
	f.exec(`INSERT INTO products (id, brand_id, category_id, category_path, status, listing_price) VALUES ($1, $2, $3, ARRAY[$3]::uuid[], 'ACTIVE', 1000)`, f.product, brand, cat)
	f.inv = repository.NewInventory(f.appPool(""))
	return f
}

// appPool connects as catalog_app, optionally with a session time zone (to tell the Vietnam date from current_date).
func (f *invFx) appPool(tz string) *pgxpool.Pool {
	cfg, err := pgxpool.ParseConfig(f.dsn)
	if err != nil {
		f.t.Fatal(err)
	}
	cfg.ConnConfig.User, cfg.ConnConfig.Password, cfg.MaxConns = "catalog_app", "x", 20
	if tz != "" {
		cfg.ConnConfig.RuntimeParams["TimeZone"] = tz
	}
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(p.Close)
	return p
}

func (f *invFx) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.admin.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *invFx) count(sql string, args ...any) (n int) {
	f.t.Helper()
	if err := f.admin.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// plainSku creates a SKU without an inventory row.
func (f *invFx) plainSku(bundle bool) string {
	id := uuid.NewString()
	f.exec(`INSERT INTO skus (id, product_id, sku_code, price, weight_grams, is_bundle) VALUES ($1, $2, $3, 1000, 100, $4)`, id, f.product, id, bundle)
	return id
}

// sku creates a SKU whose stock is the given lots (inventory.on_hand = their sum).
func (f *invFx) sku(lots ...lotSpec) string {
	id := f.plainSku(false)
	total := 0
	for _, l := range lots {
		total += l.onHand
	}
	f.exec(`INSERT INTO inventory (warehouse_id, sku_id, on_hand) VALUES ($1, $2, $3)`, f.warehouse, id, total)
	for _, l := range lots {
		f.lot(id, l)
	}
	return id
}

func (f *invFx) lot(sku string, l lotSpec) string {
	id := uuid.NewString()
	var days any
	if l.days != noExpiry {
		days = l.days
	}
	f.exec(`INSERT INTO inventory_lots (id, warehouse_id, sku_id, lot_code, expires_on, on_hand) VALUES ($1, $2, $3, $4, `+vnToday+` + $5::int, $6)`,
		id, f.warehouse, sku, l.code, days, l.onHand)
	return id
}

func (f *invFx) plain(onHand int) string { return f.sku(lotSpec{"L", noExpiry, onHand}) }

func (f *invFx) bundle(parts map[string]int) string {
	id := f.plainSku(true)
	for sku, qty := range parts {
		f.exec(`INSERT INTO bundle_components (bundle_sku_id, component_sku_id, qty) VALUES ($1, $2, $3)`, id, sku, qty)
	}
	return id
}

func (f *invFx) stock(sku string) (onHand, reserved int) {
	f.t.Helper()
	if err := f.admin.QueryRow(context.Background(), `SELECT on_hand, reserved FROM inventory WHERE sku_id = $1`, sku).Scan(&onHand, &reserved); err != nil {
		f.t.Fatal(err)
	}
	return onHand, reserved
}

func (f *invFx) lotOnHand(lot string) (n int) {
	f.t.Helper()
	return f.count(`SELECT on_hand FROM inventory_lots WHERE id = $1`, lot)
}

func (f *invFx) held(order, sku, status string) int {
	return f.count(`SELECT COALESCE(sum(qty), 0) FROM stock_reservations WHERE order_id = $1 AND sku_id = $2 AND status = $3`, order, sku, status)
}

func (f *invFx) movements(reason, ref string) int {
	return f.count(`SELECT count(*) FROM inventory_movements WHERE reason = $1 AND ref_id = $2`, reason, ref)
}

// consistent fails if the reconciliation reports any of the SKUs.
func (f *invFx) consistent(skus ...string) {
	f.t.Helper()
	bad, err := f.inv.Reconcile(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	for _, m := range bad {
		for _, s := range skus {
			if m.SkuID == s {
				f.t.Errorf("invariant broken: %+v", m)
			}
		}
	}
}

func line(sku string, qty int) model.StockLine { return model.StockLine{SkuID: sku, Qty: qty} }

func newOrder() string { return uuid.NewString() }

// A plain Reserve (a second statement of every test): fails the test on any error.
func (f *invFx) reserve(order string, lines ...model.StockLine) {
	f.t.Helper()
	if err := f.inv.Reserve(context.Background(), order, lines); err != nil {
		f.t.Fatalf("reserve: %v", err)
	}
}

// Real concurrency needs a real Postgres: one container for all of B2.7's tests, each using its own SKUs.
func TestInventory(t *testing.T) {
	f := newInvFx(t)
	ctx := context.Background()
	inv := f.inv

	t.Run("200 goroutines reserve one SKU holding 50: exactly 50 win", func(t *testing.T) {
		for round := range 20 {
			sku := f.plain(50)
			var mu sync.Mutex
			won, out := 0, 0
			var wg sync.WaitGroup
			for range 200 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(sku, 1)})
					mu.Lock()
					defer mu.Unlock()
					switch {
					case err == nil:
						won++
					case errors.Is(err, model.ErrOutOfStock):
						out++
					default:
						t.Errorf("round %d: %v", round, err)
					}
				}()
			}
			wg.Wait()
			onHand, reserved := f.stock(sku)
			if won != 50 || out != 150 || reserved != 50 || reserved > onHand {
				t.Fatalf("round %d: won=%d out=%d reserved=%d on_hand=%d", round, won, out, reserved, onHand)
			}
			f.consistent(sku)
		}
	})

	t.Run("the same order reserved 3 times holds once", func(t *testing.T) {
		sku, order := f.plain(10), newOrder()
		for range 3 {
			f.reserve(order, line(sku, 4))
		}
		if _, reserved := f.stock(sku); reserved != 4 {
			t.Errorf("reserved = %d, want 4", reserved)
		}
	})

	t.Run("reserve, release, reserve revives the reservation", func(t *testing.T) {
		sku, order := f.plain(10), newOrder()
		f.reserve(order, line(sku, 4))
		if err := inv.Release(ctx, order); err != nil {
			t.Fatal(err)
		}
		if _, reserved := f.stock(sku); reserved != 0 {
			t.Fatalf("after release reserved = %d", reserved)
		}
		f.reserve(order, line(sku, 4))
		if _, reserved := f.stock(sku); reserved != 4 || f.held(order, sku, "HELD") != 4 {
			t.Errorf("after revive reserved = %d, HELD = %d", reserved, f.held(order, sku, "HELD"))
		}
		f.consistent(sku)
	})

	t.Run("an order over the stock fails whole and leaves nothing", func(t *testing.T) {
		a, b, order := f.plain(10), f.plain(2), newOrder()
		err := inv.Reserve(ctx, order, []model.StockLine{line(a, 1), line(b, 3)})
		if !errors.Is(err, model.ErrOutOfStock) {
			t.Fatalf("err = %v", err)
		}
		if n := f.count(`SELECT count(*) FROM stock_reservations WHERE order_id = $1`, order); n != 0 {
			t.Errorf("%d reservations left", n)
		}
		if _, reserved := f.stock(a); reserved != 0 {
			t.Errorf("a reserved = %d", reserved)
		}
	})

	t.Run("release 3 times frees once; release then commit is expired", func(t *testing.T) {
		sku, order := f.plain(10), newOrder()
		f.reserve(order, line(sku, 3))
		f.reserve(newOrder(), line(sku, 2)) // someone else's hold must stay
		for range 3 {
			if err := inv.Release(ctx, order); err != nil {
				t.Fatal(err)
			}
		}
		if _, reserved := f.stock(sku); reserved != 2 {
			t.Errorf("reserved = %d, want 2", reserved)
		}
		if err := inv.Commit(ctx, order); !errors.Is(err, model.ErrReservationExpired) {
			t.Errorf("commit after release: %v", err)
		}
		if err := inv.Commit(ctx, newOrder()); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("commit unknown: %v", err)
		}
		if err := inv.Release(ctx, newOrder()); err != nil {
			t.Errorf("release unknown: %v", err)
		}
	})

	t.Run("duplicate SKUs sum; a SKU without inventory is out of stock", func(t *testing.T) {
		sku, order := f.plain(10), newOrder()
		f.reserve(order, line(sku, 2), line(sku, 3))
		if _, reserved := f.stock(sku); reserved != 5 {
			t.Errorf("reserved = %d, want 5", reserved)
		}
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(f.plainSku(false), 1)}); !errors.Is(err, model.ErrOutOfStock) {
			t.Errorf("no inventory row: %v", err)
		}
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(uuid.NewString(), 1)}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("unknown SKU: %v", err)
		}
	})

	t.Run("no deadlock between orders sharing SKUs in opposite order", func(t *testing.T) {
		a, b := f.plain(100000), f.plain(100000)
		for range 100 {
			var wg sync.WaitGroup
			for _, lines := range [][]model.StockLine{{line(a, 1), line(b, 1)}, {line(b, 1), line(a, 1)}} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if err := inv.Reserve(ctx, newOrder(), lines); err != nil {
						t.Error(err)
					}
				}()
			}
			wg.Wait()
		}
	})

	t.Run("no deadlock: reserve retry vs release of one order, release vs commit of others", func(t *testing.T) {
		a, b := f.plain(100000), f.plain(100000)
		for round := range 150 {
			x, y, z := newOrder(), newOrder(), newOrder()
			f.reserve(x, line(a, 1), line(b, 1))
			f.reserve(y, line(b, 1), line(a, 1))
			f.reserve(z, line(a, 1), line(b, 1))
			var wg sync.WaitGroup
			for _, op := range []func() error{
				func() error { return inv.Reserve(ctx, x, []model.StockLine{line(b, 1), line(a, 1)}) },
				func() error { return inv.Release(ctx, x) },
				func() error { return inv.Commit(ctx, y) },
				func() error { return inv.Release(ctx, z) },
			} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if err := op(); err != nil {
						t.Errorf("round %d: %v", round, err)
					}
				}()
			}
			wg.Wait()
			if t.Failed() {
				return
			}
		}
		f.consistent(a, b)
	})

	t.Run("FEFO: earliest unexpired lot first; expired and today's lots never", func(t *testing.T) {
		// A session zone that makes current_date differ from the Vietnam date, so that using it fails: a
		// lagging zone makes "today" look valid, a leading one makes "tomorrow" look expired.
		tz := "Etc/GMT+12"
		if f.count(`SELECT ((now() AT TIME ZONE 'Etc/GMT+12')::date <> `+vnToday+`)::int`) == 0 {
			tz = "Etc/GMT-14"
		}
		fefo := repository.NewInventory(f.appPool(tz))
		sku := f.sku(
			lotSpec{"L-MAR", 150, 5}, lotSpec{"L-DEC", 60, 5}, lotSpec{"L-OLD", -30, 5},
			lotSpec{"L-TODAY", 0, 5}, lotSpec{"L-TOMORROW", 1, 1})
		lots := map[string]string{}
		rows, err := f.admin.Query(ctx, `SELECT lot_code, id FROM inventory_lots WHERE sku_id = $1`, sku)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var code, id string
			_ = rows.Scan(&code, &id)
			lots[code] = id
		}
		rows.Close()
		order := newOrder()
		f.reserve(order, line(sku, 8))
		if err := fefo.Commit(ctx, order); err != nil {
			t.Fatal(err)
		}
		// 8 = L-TOMORROW 1 (expires first among valid), L-DEC 5, L-MAR 2
		for code, want := range map[string]int{"L-TOMORROW": 0, "L-DEC": 0, "L-MAR": 3, "L-OLD": 5, "L-TODAY": 5} {
			if got := f.lotOnHand(lots[code]); got != want {
				t.Errorf("%s on_hand = %d, want %d", code, got, want)
			}
		}
		got, err := fefo.LotOrders(ctx, lots["L-DEC"])
		if err != nil || len(got) != 1 || got[0].OrderID != order || got[0].Qty != 5 {
			t.Errorf("LotOrders = %+v, %v", got, err)
		}
		if got, _ := fefo.LotOrders(ctx, lots["L-OLD"]); len(got) != 0 {
			t.Errorf("expired lot allocated: %+v", got)
		}
		if err := fefo.Commit(ctx, order); err != nil { // idempotent
			t.Errorf("second commit: %v", err)
		}
		if onHand, reserved := f.stock(sku); onHand != 13 || reserved != 0 {
			t.Errorf("on_hand = %d reserved = %d, want 13 and 0", onHand, reserved)
		}
		f.consistent(sku)
	})

	t.Run("commit short of unexpired lots changes nothing", func(t *testing.T) {
		sku := f.sku(lotSpec{"OK", noExpiry, 3}, lotSpec{"SOON", 5, 10})
		order := newOrder()
		f.reserve(order, line(sku, 5))
		f.exec(`UPDATE inventory_lots SET expires_on = `+vnToday+` - 1 WHERE sku_id = $1 AND lot_code = 'SOON'`, sku) // expires after the reservation
		if err := inv.Commit(ctx, order); !errors.Is(err, model.ErrOutOfStock) {
			t.Fatalf("err = %v", err)
		}
		if onHand, reserved := f.stock(sku); onHand != 13 || reserved != 5 || f.held(order, sku, "HELD") != 5 {
			t.Errorf("on_hand = %d reserved = %d", onHand, reserved)
		}
		if n := f.count(`SELECT count(*) FROM lot_allocations WHERE order_id = $1`, order); n != 0 {
			t.Errorf("%d allocations left", n)
		}
	})

	t.Run("expired stock is not sellable", func(t *testing.T) {
		sku := f.sku(lotSpec{"OK", noExpiry, 3}, lotSpec{"OLD", -1, 10})
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(sku, 5)}); !errors.Is(err, model.ErrOutOfStock) {
			t.Errorf("5 with 3 unexpired: %v", err)
		}
		f.reserve(newOrder(), line(sku, 3))
		onlyOld := f.sku(lotSpec{"OLD", -1, 10})
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(onlyOld, 1)}); !errors.Is(err, model.ErrOutOfStock) {
			t.Errorf("only expired stock: %v", err)
		}
	})

	t.Run("an order_id reused with different lines is refused", func(t *testing.T) {
		a, b, order := f.plain(10), f.plain(10), newOrder()
		f.reserve(order, line(a, 2))
		for name, lines := range map[string][]model.StockLine{"qty": {line(a, 5)}, "extra SKU": {line(a, 2), line(b, 1)}, "other SKU": {line(b, 2)}} {
			if err := inv.Reserve(ctx, order, lines); !errors.Is(err, model.ErrInvalidArgument) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if _, reserved := f.stock(a); reserved != 2 {
			t.Errorf("reserved = %d, want 2", reserved)
		}
		f.reserve(order, line(a, 1), line(a, 1)) // the same lines, however written, are a retry
	})

	t.Run("a plain SKU with component rows is not expanded", func(t *testing.T) {
		a, b := f.plain(10), f.plain(10)
		f.exec(`INSERT INTO bundle_components (bundle_sku_id, component_sku_id, qty) VALUES ($1, $2, 3)`, a, b)
		f.reserve(newOrder(), line(a, 1))
		if _, rb := f.stock(b); rb != 0 {
			t.Errorf("component reserved = %d", rb)
		}
	})

	t.Run("combo: 3 × (2 A + 1 B) holds 6 A and 3 B, short B fails the whole order", func(t *testing.T) {
		a, b := f.plain(10), f.plain(3)
		combo := f.bundle(map[string]int{a: 2, b: 1})
		order := newOrder()
		f.reserve(order, line(combo, 3))
		if _, ra := f.stock(a); ra != 6 {
			t.Errorf("A reserved = %d", ra)
		}
		if _, rb := f.stock(b); rb != 3 {
			t.Errorf("B reserved = %d", rb)
		}
		o2 := newOrder()
		if err := inv.Reserve(ctx, o2, []model.StockLine{line(combo, 1), line(a, 1)}); !errors.Is(err, model.ErrOutOfStock) {
			t.Fatalf("err = %v", err)
		}
		if _, ra := f.stock(a); ra != 6 {
			t.Errorf("A reserved after failure = %d", ra)
		}
		// a combo and a plain line of its component add up
		o3 := newOrder()
		a2 := f.plain(10)
		f.reserve(o3, line(f.bundle(map[string]int{a2: 2}), 1), line(a2, 1))
		if _, r := f.stock(a2); r != 3 {
			t.Errorf("combo + plain reserved = %d, want 3", r)
		}
	})

	t.Run("nested combos, inactive components and inactive SKUs are rejected", func(t *testing.T) {
		a := f.plain(10)
		inner := f.bundle(map[string]int{a: 1})
		outer := f.bundle(map[string]int{inner: 1})
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(outer, 1)}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("nested: %v", err)
		}
		off := f.plain(10)
		withOff := f.bundle(map[string]int{off: 1})
		f.exec(`UPDATE skus SET is_active = false WHERE id = $1`, off)
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(withOff, 1)}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("inactive component: %v", err)
		}
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(off, 1)}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("inactive SKU: %v", err)
		}
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(f.plainSku(true), 1)}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("combo without components: %v", err)
		}
	})

	t.Run("restock 3 times returns to the exact lot once", func(t *testing.T) {
		sku := f.sku(lotSpec{"EARLY", 30, 4}, lotSpec{"LATE", 90, 4})
		order := newOrder()
		f.reserve(order, line(sku, 6))
		if err := inv.Commit(ctx, order); err != nil {
			t.Fatal(err)
		}
		var early string
		_ = f.admin.QueryRow(ctx, `SELECT id FROM inventory_lots WHERE sku_id = $1 AND lot_code = 'EARLY'`, sku).Scan(&early)
		for range 3 {
			if err := inv.Restock(ctx, order); err != nil {
				t.Fatal(err)
			}
		}
		if got := f.lotOnHand(early); got != 4 {
			t.Errorf("EARLY on_hand = %d, want 4", got)
		}
		if onHand, _ := f.stock(sku); onHand != 8 {
			t.Errorf("on_hand = %d, want 8", onHand)
		}
		if err := inv.Restock(ctx, newOrder()); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("restock without allocation: %v", err)
		}
		f.consistent(sku)
	})

	t.Run("restock into a lot that expired meanwhile nets zero", func(t *testing.T) {
		sku := f.sku(lotSpec{"SOON", 5, 4})
		order := newOrder()
		f.reserve(order, line(sku, 4))
		if err := inv.Commit(ctx, order); err != nil {
			t.Fatal(err)
		}
		f.exec(`UPDATE inventory_lots SET expires_on = `+vnToday+` - 1 WHERE sku_id = $1`, sku)
		for range 2 {
			if err := inv.Restock(ctx, order); err != nil {
				t.Fatal(err)
			}
		}
		if onHand, _ := f.stock(sku); onHand != 0 {
			t.Errorf("on_hand = %d, want 0", onHand)
		}
		if f.movements("RETURN_RESTOCK", order) != 1 || f.movements("EXPIRED_WRITE_OFF", order) != 1 {
			t.Errorf("want one RETURN_RESTOCK and one EXPIRED_WRITE_OFF")
		}
		f.consistent(sku)
	})

	t.Run("write-off takes only the unreserved part of an expired lot", func(t *testing.T) {
		sku := f.sku(lotSpec{"OLD", 5, 10})
		var lot string
		_ = f.admin.QueryRow(ctx, `SELECT id FROM inventory_lots WHERE sku_id = $1`, sku).Scan(&lot)
		el := model.ExpiredLot{ID: lot, WarehouseID: f.warehouse, SkuID: sku}
		order := newOrder()
		f.reserve(order, line(sku, 4))
		f.exec(`UPDATE inventory_lots SET expires_on = `+vnToday+` - 2 WHERE id = $1`, lot)
		left, err := inv.WriteOffLot(ctx, el)
		if err != nil || left != 4 {
			t.Fatalf("left = %d, err = %v", left, err)
		}
		if onHand, reserved := f.stock(sku); onHand != 4 || reserved != 4 {
			t.Errorf("on_hand = %d reserved = %d, want 4 and 4", onHand, reserved)
		}
		if err := inv.Release(ctx, order); err != nil {
			t.Fatal(err)
		}
		// the remainder of the expired lot is not sellable again
		if err := inv.Reserve(ctx, newOrder(), []model.StockLine{line(sku, 1)}); !errors.Is(err, model.ErrOutOfStock) {
			t.Errorf("reserve on expired remainder: %v", err)
		}
		if left, err := inv.WriteOffLot(ctx, el); err != nil || left != 0 { // the remainder, next run
			t.Fatalf("left = %d, err = %v", left, err)
		}
		if got := f.lotOnHand(lot); got != 0 {
			t.Errorf("lot on_hand = %d", got)
		}
		if n := f.count(`SELECT count(*) FROM inventory_movements WHERE reason = 'EXPIRED_WRITE_OFF' AND lot_id = $1`, lot); n != 2 {
			t.Errorf("%d write-off movements, want 2", n)
		}
		f.consistent(sku)
	})

	t.Run("reconciliation reports hand-corrupted rows", func(t *testing.T) {
		a, b := f.plain(10), f.plain(10)
		f.reserve(newOrder(), line(a, 2))
		f.exec(`UPDATE inventory SET reserved = 5 WHERE sku_id = $1`, a)
		f.exec(`UPDATE inventory_lots SET on_hand = 9 WHERE sku_id = $1`, b)
		bad, err := inv.Reconcile(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]model.StockMismatch{}
		for _, m := range bad {
			found[m.SkuID] = m
		}
		if m := found[a]; m.Invariant != "reserved" || m.Actual != 5 || m.Expected != 2 {
			t.Errorf("a: %+v", m)
		}
		if m := found[b]; m.Invariant != "on_hand" || m.Actual != 10 || m.Expected != 9 {
			t.Errorf("b: %+v", m)
		}
	})

	t.Run("sweeper releases reservations past the grace only", func(t *testing.T) {
		sku, old, recent := f.plain(10), newOrder(), newOrder()
		f.reserve(old, line(sku, 2))
		f.reserve(recent, line(sku, 3))
		f.exec(`UPDATE stock_reservations SET expires_at = now() - interval '41 minutes' WHERE order_id = $1`, old)
		f.exec(`UPDATE stock_reservations SET expires_at = now() - interval '39 minutes' WHERE order_id = $1`, recent)
		catalog := service.NewCatalog(service.Repositories{Inventory: inv}, nil)
		if _, err := catalog.SweepReservations(ctx, service.DefaultSweepGrace, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
			t.Fatal(err)
		}
		if f.held(old, sku, "RELEASED") != 2 || f.held(recent, sku, "HELD") != 3 {
			t.Errorf("old RELEASED = %d, recent HELD = %d", f.held(old, sku, "RELEASED"), f.held(recent, sku, "HELD"))
		}
		if _, reserved := f.stock(sku); reserved != 3 {
			t.Errorf("reserved = %d, want 3", reserved)
		}
	})

}
