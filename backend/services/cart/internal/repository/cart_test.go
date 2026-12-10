package repository_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/migrations"
)

func sku(i int) string { return fmt.Sprintf("00000000-0000-7000-8000-%012d", i) }

func user(i int) string { return fmt.Sprintf("00000000-0000-7000-9000-%012d", i) }

// set makes decide return a fixed quantity.
func set(qty int32) func([]model.Line) (int32, error) {
	return func([]model.Line) (int32, error) { return qty, nil }
}

// The tests share one throwaway Postgres, each with its own user.
func TestCart(t *testing.T) {
	ctx := context.Background()
	url := pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "cart", migrations.FS)
	pool, err := postgres.Open(ctx, url, postgres.Options{MaxConns: 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := repository.NewCart(pool)

	t.Run("lines come back oldest first and an update keeps a line's place", func(t *testing.T) {
		u := user(1)
		for i, qty := range []int32{1, 2, 3} {
			if err := repo.Apply(ctx, u, sku(10+i), int64(1000*(i+1)), set(qty)); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.Apply(ctx, u, sku(10), 5000, set(9)); err != nil { // the oldest line, changed
			t.Fatal(err)
		}
		got, err := repo.Lines(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		want := []model.Line{{SkuID: sku(10), Qty: 9, UnitPriceSeen: 5000}, {SkuID: sku(11), Qty: 2, UnitPriceSeen: 2000}, {SkuID: sku(12), Qty: 3, UnitPriceSeen: 3000}}
		if !slices.Equal(got, want) {
			t.Errorf("lines = %v, want %v", got, want)
		}
	})

	t.Run("quantity 0 removes the line, and removing a missing one is fine", func(t *testing.T) {
		u := user(2)
		if err := repo.Apply(ctx, u, sku(20), 1000, set(1)); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := repo.Apply(ctx, u, sku(20), 0, set(0)); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := repo.Lines(ctx, u); err != nil || len(got) != 0 {
			t.Errorf("lines = %v, %v; want none", got, err)
		}
	})

	t.Run("an error from decide writes nothing and comes back as it is", func(t *testing.T) {
		u := user(3)
		boom := errors.New("refused")
		if err := repo.Apply(ctx, u, sku(30), 1000, func([]model.Line) (int32, error) { return 5, boom }); !errors.Is(err, boom) {
			t.Errorf("err = %v, want %v", err, boom)
		}
		if got, _ := repo.Lines(ctx, u); len(got) != 0 {
			t.Errorf("lines = %v after a refused change", got)
		}
	})

	t.Run("a bad quantity is stopped by the database", func(t *testing.T) {
		if err := repo.Apply(ctx, user(4), sku(40), 1000, set(100)); err == nil {
			t.Error("quantity 100 was stored")
		}
	})

	t.Run("one user's carts do not mix with another's", func(t *testing.T) {
		if err := repo.Apply(ctx, user(5), sku(50), 1000, set(1)); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.Lines(ctx, user(6)); len(got) != 0 {
			t.Errorf("user 6 sees %v", got)
		}
	})

	// The row lock is the guarantee: without it two adds read the same quantity and one is lost.
	t.Run("parallel adds of the same SKU all count", func(t *testing.T) {
		u := user(7)
		add := func(lines []model.Line) (int32, error) {
			var have int32
			for _, l := range lines {
				have = l.Qty
			}
			return have + 1, nil
		}
		parallel(20, func(int) error { return repo.Apply(ctx, u, sku(70), 1000, add) }, t)
		got, err := repo.Lines(ctx, u)
		if err != nil || len(got) != 1 || got[0].Qty != 20 {
			t.Errorf("lines = %v, %v; want one line of 20", got, err)
		}
	})

	t.Run("the line limit holds when many SKUs arrive at once", func(t *testing.T) {
		u := user(8)
		limited := func(lines []model.Line) (int32, error) {
			if len(lines) >= model.MaxLines {
				return 0, errors.New("full")
			}
			return 1, nil
		}
		var mu sync.Mutex
		refused := 0
		parallel(model.MaxLines+10, func(i int) error {
			err := repo.Apply(ctx, u, sku(800+i), 1000, limited)
			if err != nil && err.Error() == "full" {
				mu.Lock()
				refused++
				mu.Unlock()
				return nil
			}
			return err
		}, t)
		got, _ := repo.Lines(ctx, u)
		if len(got) != model.MaxLines || refused != 10 {
			t.Errorf("%d lines and %d refused, want %d and 10", len(got), refused, model.MaxLines)
		}
	})

	// B5.2: the guest cart id is recorded in the same transaction as the lines.
	grow := func(by int32) func([]model.Line) []model.Line {
		return func(lines []model.Line) []model.Line {
			var have int32
			for _, l := range lines {
				have += l.Qty
			}
			return []model.Line{{SkuID: sku(90), Qty: have + by, UnitPriceSeen: 1000}}
		}
	}
	t.Run("a guest cart merges once, however often it is sent", func(t *testing.T) {
		u := user(9)
		for i, want := range []bool{true, false, false} {
			called := false
			merged, err := repo.Merge(ctx, u, sku(900), func(l []model.Line) []model.Line { called = true; return grow(2)(l) })
			if err != nil || merged != want || called != want {
				t.Fatalf("merge %d: merged %v, decide called %v, %v", i, merged, called, err)
			}
		}
		if got, _ := repo.Lines(ctx, u); len(got) != 1 || got[0].Qty != 2 {
			t.Errorf("lines = %v, want one line of 2", got)
		}
	})

	t.Run("the same guest cart sent at once, or by another account, merges once", func(t *testing.T) {
		var mu sync.Mutex
		wins := 0
		count := func(merged bool, err error) error {
			if merged {
				mu.Lock()
				wins++
				mu.Unlock()
			}
			return err
		}
		parallel(10, func(int) error { return count(repo.Merge(ctx, user(10), sku(901), grow(1))) }, t)
		parallel(6, func(i int) error { return count(repo.Merge(ctx, user(11+i), sku(902), grow(1))) }, t)
		if wins != 2 {
			t.Errorf("%d merges won, want 2 (one per guest cart)", wins)
		}
		if got, _ := repo.Lines(ctx, user(10)); len(got) != 1 || got[0].Qty != 1 {
			t.Errorf("user 10 lines = %v, want one line of 1", got)
		}
		owners := 0
		for i := range 6 {
			if got, _ := repo.Lines(ctx, user(11+i)); len(got) == 1 {
				owners++
			}
		}
		if owners != 1 {
			t.Errorf("%d accounts got the guest cart, want 1", owners)
		}
	})

	t.Run("a merge that fails leaves the guest cart id free for the retry", func(t *testing.T) {
		u := user(20)
		bad := func([]model.Line) []model.Line { return []model.Line{{SkuID: sku(91), Qty: 100, UnitPriceSeen: 1000}} } // violates the CHECK
		if _, err := repo.Merge(ctx, u, sku(903), bad); err == nil {
			t.Fatal("quantity 100 was stored")
		}
		if merged, err := repo.Merge(ctx, u, sku(903), grow(1)); err != nil || !merged {
			t.Errorf("the retry: merged %v, %v", merged, err)
		}
	})

	t.Run("a wishlist keeps each product once, newest first, and never more than 200", func(t *testing.T) {
		u := user(30)
		for _, p := range []int{1, 2, 3, 2} {
			if err := repo.AddWishlist(ctx, u, sku(3000+p)); err != nil {
				t.Fatal(err)
			}
		}
		got, err := repo.Wishlist(ctx, u)
		if err != nil || len(got) != 3 || got[0] != sku(3003) || got[2] != sku(3001) {
			t.Errorf("wishlist = %v, %v; want 3003, 3002, 3001", got, err)
		}
		if err := repo.RemoveWishlist(ctx, u, sku(3002)); err != nil {
			t.Fatal(err)
		}
		if err := repo.RemoveWishlist(ctx, u, sku(3002)); err != nil { // not there: fine
			t.Fatal(err)
		}

		full := user(31)
		var mu sync.Mutex
		refused := 0
		parallel(model.MaxWishlist+15, func(i int) error {
			err := repo.AddWishlist(ctx, full, sku(4000+i))
			if errors.Is(err, model.ErrLimitReached) {
				mu.Lock()
				refused++
				mu.Unlock()
				return nil
			}
			return err
		}, t)
		if got, _ := repo.Wishlist(ctx, full); len(got) != model.MaxWishlist || refused != 15 {
			t.Errorf("%d favourites and %d refused, want %d and 15", len(got), refused, model.MaxWishlist)
		}
		if err := repo.AddWishlist(ctx, full, sku(4000)); err != nil { // already there: let in even when full
			t.Errorf("a product already on a full list: %v", err)
		}
	})

	// B8.6: tracking learns of favourites from these events, so each real change is one event and nothing else is.
	t.Run("a wishlist change is one event, and a change that did not happen is none", func(t *testing.T) {
		u := user(32)
		for _, p := range []int{1, 2, 1} { // the second add of 1 changes nothing
			if err := repo.AddWishlist(ctx, u, sku(3200+p)); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range []int{9, 1, 1} { // 9 was never there; 1 is removed once
			if err := repo.RemoveWishlist(ctx, u, sku(3200+p)); err != nil {
				t.Fatal(err)
			}
		}
		want := []struct {
			product string
			action  eventsv1.WishlistAction
		}{{sku(3201), eventsv1.WishlistAction_WISHLIST_ACTION_ADDED}, {sku(3202), eventsv1.WishlistAction_WISHLIST_ACTION_ADDED}, {sku(3201), eventsv1.WishlistAction_WISHLIST_ACTION_REMOVED}}
		got := wishlistEvents(ctx, t, pool, u)
		if len(got) != len(want) {
			t.Fatalf("%d events, want %d: %v", len(got), len(want), got)
		}
		for i, w := range want {
			if got[i].GetUserId() != u || got[i].GetProductId() != w.product || got[i].GetAction() != w.action || got[i].GetEventId() == "" {
				t.Errorf("event %d = %v, want %s %v for %s", i, got[i], w.product, w.action, u)
			}
		}

		full := user(33) // a refused add leaves no event behind
		for i := range model.MaxWishlist {
			if err := repo.AddWishlist(ctx, full, sku(3300+i)); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.AddWishlist(ctx, full, sku(3300+model.MaxWishlist)); !errors.Is(err, model.ErrLimitReached) {
			t.Fatalf("the add over the limit: %v", err)
		}
		if n := len(wishlistEvents(ctx, t, pool, full)); n != model.MaxWishlist {
			t.Errorf("%d events for %d favourites", n, model.MaxWishlist)
		}
	})

	// Account deletion (database-design.html §10): nothing of the user is left, and nobody else is touched.
	t.Run("deleting a user's data leaves nothing that names them and spares the others", func(t *testing.T) {
		gone, kept := user(40), user(41)
		for _, u := range []string{gone, kept} {
			if err := repo.Apply(ctx, u, sku(50), 1000, set(2)); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.Merge(ctx, u, sku(5000+int(u[len(u)-1]-'0')), grow(1)); err != nil {
				t.Fatal(err)
			}
			if err := repo.AddWishlist(ctx, u, sku(60)); err != nil {
				t.Fatal(err)
			}
		}
		if hits, err := pgtest.Leftovers(ctx, pool, gone); err != nil || len(hits) == 0 {
			t.Fatalf("the scan finds nothing before the deletion (%v, %v): it checks nothing", hits, err)
		}
		if err := deleteData(ctx, pool, repo, gone); err != nil {
			t.Fatal(err)
		}
		if hits, err := pgtest.Leftovers(ctx, pool, gone); err != nil || len(hits) != 0 {
			t.Errorf("left after the deletion: %v, %v", hits, err)
		}
		if l, _ := repo.Lines(ctx, kept); len(l) != 2 { // the cart line and the merged line
			t.Errorf("the other user's lines = %v", l)
		}
		if w, _ := repo.Wishlist(ctx, kept); len(w) != 1 {
			t.Errorf("the other user's wishlist = %v", w)
		}
		if err := deleteData(ctx, pool, repo, gone); err != nil { // a second call (the event may arrive twice)
			t.Error(err)
		}
	})
}

// deleteData runs DeleteUserData in a transaction, as the user.deleted consumer does.
func deleteData(ctx context.Context, pool *pgxpool.Pool, repo *repository.Cart, userID string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return repo.DeleteUserData(ctx, tx, userID) })
}

// parallel runs fn n times at once and fails the test on any error.
func parallel(n int, fn func(i int) error, t *testing.T) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Go(func() { errs <- fn(i) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

// wishlistEvents are the cart.wishlist_changed events written for the user, oldest first.
func wishlistEvents(ctx context.Context, t *testing.T, pool *pgxpool.Pool, userID string) []*eventsv1.WishlistChanged {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT event_type, payload FROM outbox WHERE aggregate_id = $1 ORDER BY id`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []*eventsv1.WishlistChanged
	for rows.Next() {
		var typ string
		var payload []byte
		if err := rows.Scan(&typ, &payload); err != nil {
			t.Fatal(err)
		}
		ev := &eventsv1.WishlistChanged{}
		if typ != "cart.wishlist_changed" || proto.Unmarshal(payload, ev) != nil {
			t.Fatalf("outbox row %q: not a WishlistChanged", typ)
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
