package service_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/migrations"
)

var (
	skuA, skuMilk, skuGift, addr, longName = uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	ctx                                    = context.Background()
)

// catalogFake is catalog as far as order can tell: it models the hold of each order id (HELD, COMMITTED,
// RELEASED or EXPIRED), records the calls, and lets a test run code (or fail, or never return) inside Reserve.
type catalogFake struct {
	mu        sync.Mutex
	price     int64
	stock     bool
	reserves  map[string]int
	releases  map[string]int
	commits   map[string]int
	state     map[string]string
	onReserve func(orderID string) error
	commitErr error                   // what Commit answers instead of selling
	anySku    bool                    // every SKU id but the gift is for sale at c.price
	giftOut   bool                    // the gift SKU has no stock: a Reserve that holds it is refused
	lines     map[string][]model.Line // order id -> the lines of its last Reserve
	sale      string                  // a flash sale id: skuA is quoted at c.price as its sale price, with c.regular as the regular one
	regular   int64
}

func (c *catalogFake) Quote(_ context.Context, ids []string, _ string) (map[string]model.Quote, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]model.Quote{}
	if len(ids) > 100 { // what catalog's GetPrices takes
		return nil, model.ErrUnavailable
	}
	for _, id := range ids {
		if c.anySku && id != skuGift {
			out[id] = model.Quote{Price: c.price, ProductID: uuid.NewString(), Name: "Hàng", Code: "H"}
			continue
		}
		switch id {
		case skuA:
			out[id] = model.Quote{Price: c.price, ProductID: uuid.NewString(), Name: "Sữa", Variant: "800g", Code: "SUA-800", Regular: c.regular, FlashSaleID: c.sale}
		case skuMilk:
			out[id] = model.Quote{Price: 2000, ProductID: uuid.NewString(), Name: "Sữa công thức", Code: "CT-1", Restricted: true}
		case skuGift:
			out[id] = model.Quote{Price: 300, ProductID: uuid.NewString(), Name: "Khăn", Code: "KHAN"}
		}
	}
	return out, nil
}

func (c *catalogFake) Reserve(_ context.Context, orderID string, lines []model.Line) error {
	c.mu.Lock()
	c.reserves[orderID]++
	c.lines[orderID] = lines
	hook, stock := c.onReserve, c.stock && !(c.giftOut && slices.ContainsFunc(lines, func(l model.Line) bool { return l.SkuID == skuGift }))
	c.mu.Unlock()
	if hook != nil {
		if err := hook(orderID); err != nil {
			return err
		}
	}
	if !stock {
		return model.ErrOutOfStock
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state[orderID] != "COMMITTED" { // a sold order stays sold; anything else is held again
		c.state[orderID] = "HELD"
	}
	return nil
}

func (c *catalogFake) Commit(_ context.Context, orderID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.commits[orderID]++
	if c.commitErr != nil {
		return c.commitErr
	}
	switch c.state[orderID] {
	case "HELD":
		c.state[orderID] = "COMMITTED"
	case "COMMITTED":
	default:
		return model.ErrHoldExpired
	}
	return nil
}

func (c *catalogFake) Release(_ context.Context, orderID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.releases[orderID]++
	if c.state[orderID] == "HELD" {
		c.state[orderID] = "RELEASED"
	}
	return nil
}

func (c *catalogFake) held() (ids []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id := range c.reserves {
		ids = append(ids, id)
	}
	return ids
}

type addressFake struct{}

func (addressFake) Address(_ context.Context, _, id string) (model.Address, error) {
	if id == longName {
		return model.Address{Recipient: strings.Repeat("x", 101), Phone: "+84912345678", ProvinceCode: "P1", WardCode: "W1", Street: "s", Text: "t"}, nil // over the 100 characters orders allows
	}
	if id != addr {
		return model.Address{}, model.ErrNotFound
	}
	return model.Address{Recipient: "Mẹ Bé", Phone: "+84912345678", ProvinceCode: "P1", WardCode: "W1", Street: "18 Trần Duy Hưng", Text: "18 Trần Duy Hưng, Phường B, Hà Nội"}, nil
}

// paymentFake is payment as far as order can tell: one payment per order, with the status a test sets.
type paymentFake struct {
	mu        sync.Mutex
	ids       map[string]string   // order id -> payment id
	status    map[string]string   // order id -> payment status
	amounts   map[string]int64    // order id -> amount
	creates   map[string]int      // order id -> calls to Create
	refunds   map[string][]string // payment id -> the reasons it was refunded for
	createErr error
	buyer     model.Buyer         // of the last Create
	cod       *model.CODStatement // of the last RecordCOD, and its lines
	codLines  []model.CODLine
	codRes    model.CODRecorded
	codErr    error
}

func (p *paymentFake) Create(_ context.Context, orderID, method string, amount int64, _ time.Time, buyer model.Buyer) (model.Payment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.buyer = buyer
	p.creates[orderID]++
	p.amounts[orderID] = amount
	if p.createErr != nil {
		return model.Payment{}, p.createErr
	}
	if p.ids[orderID] == "" {
		p.ids[orderID], p.status[orderID] = uuid.NewString(), "PENDING"
		if method == "COD" {
			p.status[orderID] = "PENDING_COD"
		}
	}
	out := model.Payment{ID: p.ids[orderID], Status: p.status[orderID]}
	if out.Status == "PENDING" {
		out.RedirectURL = "/sandbox/pay/" + out.ID
	}
	return out, nil
}

// firstOrder is the id of an order Create was called for.
func (p *paymentFake) firstOrder() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id := range p.creates {
		return id
	}
	return ""
}

func (p *paymentFake) Of(_ context.Context, orderID string) (model.Payment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids[orderID] == "" {
		return model.Payment{}, model.ErrNotFound
	}
	return model.Payment{ID: p.ids[orderID], Status: p.status[orderID], Amount: p.amounts[orderID]}, nil
}

func (p *paymentFake) RecordCOD(_ context.Context, _ string, st model.CODStatement, lines []model.CODLine) (model.CODRecorded, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cod, p.codLines = &st, lines
	return p.codRes, p.codErr
}

func (p *paymentFake) Refund(_ context.Context, paymentID, reason string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refunds[paymentID] = append(p.refunds[paymentID], reason)
	return nil
}

type env struct {
	user string // the shopper of this subtest: the database is shared, so counts are taken for them
	t    *testing.T
	pool *pgxpool.Pool
	cat  *catalogFake
	pay  *paymentFake
	svc  *service.Order
}

// newEnv is a throwaway Postgres shared by the subtests, which each get their own fake catalog and service.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool, err := postgres.Open(ctx, pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "order", migrations.FS), postgres.Options{MaxConns: 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return &env{t: t, pool: pool}
}

func (e *env) sub(t *testing.T) *env {
	cat := &catalogFake{price: 1000, stock: true, reserves: map[string]int{}, releases: map[string]int{}, commits: map[string]int{}, state: map[string]string{}, lines: map[string][]model.Line{}}
	pay := &paymentFake{ids: map[string]string{}, status: map[string]string{}, amounts: map[string]int64{}, creates: map[string]int{}, refunds: map[string][]string{}}
	return &env{user: uuid.NewString(), t: t, pool: e.pool, cat: cat, pay: pay, svc: service.New(repository.NewOrder(e.pool), cat, addressFake{}, pay, slog.New(slog.NewTextHandler(io.Discard, nil)), model.DefaultTunables)}
}

func (e *env) count(sql string, args ...any) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) orders() int { return e.count(`SELECT count(*) FROM orders WHERE user_id = $1`, e.user) }

// expire makes the key look held by a request that ran out of time (the lock lasts 30 s).
func (e *env) expire(key string) {
	e.t.Helper()
	if _, err := e.pool.Exec(ctx, `UPDATE idempotency_keys SET locked_until = now() - interval '1 second' WHERE key = $1`, key); err != nil {
		e.t.Fatal(err)
	}
}

func newKey() string { return uuid.NewString() }

func request(key string, qty int32) model.Request {
	return model.Request{Key: key, Lines: []model.Line{{SkuID: skuA, Qty: qty, ExpectedPrice: 1000}}, AddressID: addr, Method: "COD", Locale: "vi"}
}

func (e *env) create(user, key string, qty int32) model.Result {
	e.t.Helper()
	res, err := e.svc.Create(ctx, user, "token", request(key, qty))
	if err != nil {
		e.t.Fatalf("create: %v", err)
	}
	return res
}

func TestCreateOrder(t *testing.T) {
	e := newEnv(t)
	for name, f := range map[string]func(*testing.T, *env, string){
		"the same request five times in a row places one order":              sequential,
		"five at once place one order, the rest are told to ask again":       parallel,
		"the same key for another request is refused":                        reused,
		"another shopper's key is not the same key":                          otherShopper,
		"a crash after the stock was held ends with one order and hold":      crashAfterReserve,
		"a request that ran out of time cannot overwrite its successor":      fencing,
		"a refusal frees the key, and releases what an earlier try held":     refusals,
		"a failure that says nothing frees the key for the same order":       transient,
		"a caller that gives up does not stop the order":                     callerGivesUp,
		"the order keeps what the shopper bought":                            snapshot,
		"an order the database refuses releases its stock and frees the key": rejected,
	} {
		t.Run(name, func(t *testing.T) { s := e.sub(t); f(t, s, s.user) })
	}
}

func sequential(t *testing.T, e *env, user string) {
	key := newKey()
	first := e.create(user, key, 2)
	if first.Order == nil {
		t.Fatalf("no order: %+v", first)
	}
	for range 4 {
		if again := e.create(user, key, 2); !reflect.DeepEqual(again, first) {
			t.Fatalf("again = %+v, want %+v", again.Order, first.Order)
		}
	}
	if e.orders() != 1 || e.cat.reserves[first.Order.ID] != 1 || len(e.cat.held()) != 1 {
		t.Errorf("%d orders, holds %v", e.orders(), e.cat.reserves)
	}
	if n := e.count(`SELECT count(*) FROM outbox WHERE event_type = 'order.created' AND aggregate_id = $1`, first.Order.ID); n != 1 {
		t.Errorf("%d order.created events", n)
	}
}

func parallel(t *testing.T, e *env, user string) {
	e.cat.onReserve = func(string) error { time.Sleep(300 * time.Millisecond); return nil } // long enough for the others to arrive
	key := newKey()
	results := make([]model.Result, 5)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			var err error
			if results[i], err = e.svc.Create(ctx, user, "token", request(key, 1)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var placed *model.Order
	for _, r := range results {
		switch {
		case r.Order != nil && placed == nil:
			placed = r.Order
		case r.Refusal != model.RefusalInProgress:
			t.Errorf("result %+v: want one order and IDEMPOTENCY_IN_PROGRESS for the rest", r)
		}
	}
	if placed == nil || e.orders() != 1 {
		t.Fatalf("placed %v, %d orders", placed, e.orders())
	}
	if again := e.create(user, key, 1); again.Order == nil || again.Order.ID != placed.ID {
		t.Errorf("asking again: %+v", again)
	}
}

func reused(t *testing.T, e *env, user string) {
	key := newKey()
	e.create(user, key, 1)
	if res := e.create(user, key, 2); res.Refusal != model.RefusalKeyReused || res.Order != nil {
		t.Errorf("another quantity: %+v", res)
	}
	held := newKey() // reused while the first request is still being worked on
	e.cat.onReserve = func(string) error {
		if res := e.create(user, held, 2); res.Refusal != model.RefusalKeyReused {
			t.Errorf("another quantity while in progress: %+v", res)
		}
		return nil
	}
	e.create(user, held, 1)
}

func otherShopper(t *testing.T, e *env, user string) {
	key := newKey()
	a, b := e.create(user, key, 1), e.create(uuid.NewString(), key, 1)
	if a.Order == nil || b.Order == nil || a.Order.ID == b.Order.ID {
		t.Errorf("a = %+v, b = %+v", a.Order, b.Order)
	}
}

// crash runs Create in a goroutine that dies inside Reserve, as the process would: nothing after it runs.
func (e *env) crash(user, key string) {
	e.cat.onReserve = func(string) error { runtime.Goexit(); return nil }
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = e.svc.Create(ctx, user, "token", request(key, 1))
	}()
	<-done
	e.cat.onReserve = nil
}

func crashAfterReserve(t *testing.T, e *env, user string) {
	key := newKey()
	e.crash(user, key)
	if res := e.create(user, key, 1); res.Refusal != model.RefusalInProgress {
		t.Fatalf("at once after the crash: %+v", res)
	}
	e.expire(key)
	res := e.create(user, key, 1)
	if res.Order == nil || e.orders() != 1 {
		t.Fatalf("after the lock ran out: %+v, %d orders", res, e.orders())
	}
	if held := e.cat.held(); len(held) != 1 || held[0] != res.Order.ID || e.cat.reserves[res.Order.ID] != 2 {
		t.Errorf("holds %v for order %s: want one id, asked twice", e.cat.reserves, res.Order.ID)
	}
}

func fencing(t *testing.T, e *env, user string) {
	key := newKey()
	stalled, resume := make(chan struct{}), make(chan struct{})
	e.cat.onReserve = func(string) error {
		close(stalled)
		<-resume
		return nil
	}
	var slow model.Result
	done := make(chan struct{})
	go func() {
		defer close(done)
		slow = e.create(user, key, 1)
	}()
	<-stalled
	e.cat.onReserve = nil
	e.expire(key) // the slow request has passed its hold
	quick := e.create(user, key, 1)
	close(resume)
	<-done
	if quick.Order == nil || slow.Refusal != model.RefusalInProgress || slow.Order != nil {
		t.Fatalf("quick = %+v, slow = %+v", quick, slow)
	}
	if again := e.create(user, key, 1); !reflect.DeepEqual(again, quick) || e.orders() != 1 || e.count(`SELECT count(*) FROM outbox o JOIN orders r ON r.id = o.aggregate_id WHERE o.event_type = 'order.created' AND r.user_id = $1`, user) != 1 {
		t.Errorf("stored answer %+v, want %+v; %d orders", again.Order, quick.Order, e.orders())
	}
}

func refusals(t *testing.T, e *env, user string) {
	keys := func() int { return e.count(`SELECT count(*) FROM idempotency_keys WHERE user_id = $1`, user) }
	// A price that moved: nothing was held, the key is free, and the same key works once the shopper has the new price.
	key := newKey()
	e.cat.price = 1500
	if res := e.create(user, key, 1); res.Refusal != model.RefusalPriceChanged || res.Price != 1500 || res.SkuID != skuA || keys() != 0 || len(e.cat.held()) != 0 {
		t.Fatalf("price changed: %+v, %d keys, holds %v", res, keys(), e.cat.reserves)
	}
	e.cat.price = 1000
	e.create(user, key, 1)
	// Out of stock.
	e.cat.stock = false
	if res := e.create(user, newKey(), 1); res.Refusal != model.RefusalOutOfStock || keys() != 1 {
		t.Errorf("out of stock: %+v, %d keys", res, keys())
	}
	// A refusal after a takeover releases what the dead attempt held.
	e.cat.stock = true
	again := newKey()
	e.crash(user, again)
	e.expire(again)
	e.cat.price = 2000
	res := e.create(user, again, 1)
	var held string
	for _, id := range e.cat.held() {
		if e.cat.releases[id] == 1 {
			held = id
		}
	}
	if res.Refusal != model.RefusalPriceChanged || held == "" || e.count(`SELECT count(*) FROM idempotency_keys WHERE key = $1`, again) != 0 {
		t.Errorf("takeover then refused: %+v, releases %v", res, e.cat.releases)
	}
	// Not the shopper's address.
	bad := request(newKey(), 1)
	bad.AddressID = uuid.NewString()
	if res, err := e.svc.Create(ctx, user, "token", bad); err != nil || res.Refusal != model.RefusalAddressNotFound {
		t.Errorf("address: %+v, %v", res, err)
	}
	// A SKU catalog does not sell.
	unknown := request(newKey(), 1)
	unknown.Lines[0].SkuID = uuid.NewString()
	if res, err := e.svc.Create(ctx, user, "token", unknown); err != nil || res.Refusal != model.RefusalSkuUnavailable || res.SkuID != unknown.Lines[0].SkuID {
		t.Errorf("sku: %+v, %v", res, err)
	}
}

func rejected(t *testing.T, e *env, user string) {
	in := request(newKey(), 1)
	in.AddressID = longName
	for range 2 { // asking again changes nothing, and must not pile up holds
		if _, err := e.svc.Create(ctx, user, "token", in); !errors.Is(err, model.ErrRejected) {
			t.Fatalf("err = %v", err)
		}
	}
	held := e.cat.held()
	if len(held) != 2 || e.cat.releases[held[0]] != 1 || e.cat.releases[held[1]] != 1 || e.count(`SELECT count(*) FROM idempotency_keys WHERE user_id = $1`, user) != 0 || e.orders() != 0 {
		t.Errorf("holds %v, releases %v", e.cat.reserves, e.cat.releases)
	}
}

func transient(t *testing.T, e *env, user string) {
	key := newKey()
	e.cat.onReserve = func(string) error { return model.ErrUnavailable }
	if _, err := e.svc.Create(ctx, user, "token", request(key, 1)); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	e.cat.onReserve = nil
	res := e.create(user, key, 1) // at once: no waiting for the lock to run out
	if held := e.cat.held(); res.Order == nil || len(held) != 1 || held[0] != res.Order.ID || e.cat.reserves[res.Order.ID] != 2 {
		t.Errorf("order %+v, holds %v: want one order id, asked twice", res.Order, e.cat.reserves)
	}
}

func callerGivesUp(t *testing.T, e *env, user string) {
	gone, giveUp := context.WithCancel(ctx)
	e.cat.onReserve = func(string) error { giveUp(); time.Sleep(50 * time.Millisecond); return nil }
	res, err := e.svc.Create(gone, user, "token", request(newKey(), 1))
	if err != nil || res.Order == nil || e.orders() != 1 {
		t.Errorf("%+v, %v, %d orders", res, err, e.orders())
	}
}

func snapshot(t *testing.T, e *env, user string) {
	res := e.create(user, newKey(), 3)
	var name, variant, code, text string
	var price int64
	var qty int32
	if err := e.pool.QueryRow(ctx, `SELECT i.product_name, i.variant_label, i.sku_code, i.unit_price, i.qty, o.ship_address_text
		FROM order_items i JOIN orders o ON o.id = i.order_id WHERE o.id = $1`, res.Order.ID).Scan(&name, &variant, &code, &price, &qty, &text); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%s|%s|%s|%d|%d|%s", name, variant, code, price, qty, text); got != "Sữa|800g|SUA-800|1000|3|18 Trần Duy Hưng, Phường B, Hà Nội" || res.Order.Total != 3000 || res.Order.Status != "CONFIRMED" {
		t.Errorf("%q, order %+v", got, res.Order)
	}
}

// What cannot be an order is refused before anything is claimed or asked.
func TestARequestThatCannotBeAnOrderIsRefusedAtTheDoor(t *testing.T) {
	svc := service.New(nil, nil, nil, nil, nil, model.DefaultTunables) // nothing may be called
	ok := request(newKey(), 1)
	for name, mutate := range map[string]func(*model.Request){
		"a short key":       func(r *model.Request) { r.Key = "short" },
		"no lines":          func(r *model.Request) { r.Lines = nil },
		"101 lines":         func(r *model.Request) { r.Lines = make([]model.Line, 101) },
		"quantity 0":        func(r *model.Request) { r.Lines[0].Qty = 0 },
		"quantity 100":      func(r *model.Request) { r.Lines[0].Qty = 100 },
		"no expected price": func(r *model.Request) { r.Lines[0].ExpectedPrice = 0 },
		"a SKU twice":       func(r *model.Request) { r.Lines = append(r.Lines, r.Lines[0]) },
		"an upper-case id":  func(r *model.Request) { r.Lines[0].SkuID = "00000000-0000-7000-8000-00000000000A" },
		"a bad address id":  func(r *model.Request) { r.AddressID = "x" },
		"no payment method": func(r *model.Request) { r.Method = "UNSPECIFIED" },
		"another locale":    func(r *model.Request) { r.Locale = "fr" },
		"a note over 500":   func(r *model.Request) { r.Note = string(make([]rune, 501)) },
	} {
		in := ok
		in.Lines = append([]model.Line(nil), ok.Lines...)
		mutate(&in)
		if _, err := svc.Create(ctx, "u", "token", in); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The order stays (accounting) without the person; the keys go (docs/database-design.html §10).
func TestDeletingAnAccountLeavesNoTraceOfItInTheOrderDatabase(t *testing.T) {
	e := newEnv(t).sub(t)
	in := request(newKey(), 1)
	in.Note = "giao giờ hành chính"
	res, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil || res.Order == nil {
		t.Fatalf("%+v, %v", res, err)
	}
	if hits, _ := pgtest.Leftovers(ctx, e.pool, e.user); len(hits) == 0 {
		t.Fatal("the scan finds nothing before the deletion: it would prove nothing")
	}
	if err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error { return repository.NewOrder(e.pool).DeleteUserData(ctx, tx, e.user) }); err != nil {
		t.Fatal(err)
	}
	// The order.* events name the shopper until the relay sends them and the cleanup removes them (7 days), as user's
	// user.deleted does: user/internal/testdb allows the same column for the same reason (docs/database-design.html §10).
	hits, err := pgtest.Leftovers(ctx, e.pool, e.user)
	if i := slices.Index(hits, "outbox.payload"); i >= 0 {
		hits = slices.Delete(hits, i, i+1)
	}
	if err != nil || len(hits) != 0 {
		t.Errorf("still there: %v, %v", hits, err)
	}
	if n := e.count(`SELECT count(*) FROM orders WHERE id = $1 AND customer_note IS NULL AND ship_phone_e164 IS NOT NULL`, res.Order.ID); n != 1 {
		t.Errorf("the order must stay, without its note, with its shipping snapshot: %d", n)
	}
}

func TestTheBuyerReachesPaymentAndIsNotPartOfTheRequest(t *testing.T) {
	e := newEnv(t).sub(t)
	in := request(newKey(), 1)
	in.Method, in.ClientIP = "VNPAY", "203.0.113.7"
	first, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil || first.Order == nil || e.pay.buyer != (model.Buyer{IP: "203.0.113.7", Locale: "vi"}) {
		t.Fatalf("first: %+v, %v, buyer %+v", first, err, e.pay.buyer)
	}
	in.ClientIP = "198.51.100.9" // the shopper retried from another network
	again, err := e.svc.Create(ctx, e.user, "token", in)
	if err != nil || again.Refusal != model.RefusalNone || again.Order.ID != first.Order.ID {
		t.Errorf("same key, other address: %+v, %v", again, err)
	}
}
