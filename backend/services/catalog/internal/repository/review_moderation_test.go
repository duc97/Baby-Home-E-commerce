package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/repository"
)

// review inserts a review of the product directly; a PUBLISHED one is published at `at`.
func (f *listFx) review(product, status string, rating int, at time.Time) string {
	id := uuid.NewString()
	var published any
	if status == "PUBLISHED" {
		published = at
	}
	f.exec(`INSERT INTO reviews (id, product_id, user_id, order_id, display_name, rating, body, status, created_at, published_at)
	        VALUES ($1, $2, $3, $4, 'Ngọc A.', $5, 'tốt', $6, $7, $8)`, id, product, uuid.NewString(), uuid.NewString(), rating, status, at, published)
	return id
}

func TestTheRatingTotalsFollowThePublishedReviewsAndReturnToZeroWithTheLastOne(t *testing.T) {
	f := newListFx(t)
	f.wire()
	ctx, repo, now := context.Background(), repository.NewReviews(f.appPool("")), time.Now()
	p := f.newProduct("ACTIVE", false, 1000)
	a := f.review(p, "PUBLISHED", 5, now)
	b := f.review(p, "PUBLISHED", 4, now)
	c := f.review(p, "PUBLISHED", 4, now)
	f.review(p, "PENDING", 1, now)
	f.review(p, "REJECTED", 1, now)
	totals := func() (sum, count int64) {
		t.Helper()
		if _, err := f.listing.RefreshProductStats(ctx, now); err != nil {
			t.Fatal(err)
		}
		rs, err := repo.Ratings(ctx, []string{p})
		if err != nil || len(rs) != 1 {
			t.Fatalf("ratings: %v, %v", rs, err)
		}
		return rs[0].Sum, rs[0].Count
	}
	if sum, count := totals(); sum != 13 || count != 3 {
		t.Errorf("totals = %d / %d, want 13 / 3 (only the published ones)", sum, count)
	}
	// Nothing was sold, so only a rating changes from here on: it must still be written.
	if _, err := repo.SetStatus(ctx, uuid.New(), a, "REJECTED"); err != nil {
		t.Fatal(err)
	}
	if sum, count := totals(); sum != 8 || count != 2 {
		t.Errorf("after a rejection %d / %d, want 8 / 2", sum, count)
	}
	for _, id := range []string{b, c} {
		if _, err := repo.SetStatus(ctx, uuid.New(), id, "REJECTED"); err != nil {
			t.Fatal(err)
		}
	}
	if sum, count := totals(); sum != 0 || count != 0 {
		t.Errorf("after the last rejection %d / %d, want 0 / 0", sum, count)
	}
	if rs, err := repo.Ratings(ctx, []string{uuid.NewString()}); err != nil || len(rs) != 0 {
		t.Errorf("an unknown product: %v, %v", rs, err)
	}
}

func TestADecisionIsAuditedOnceKeepsTheFirstPublicationAndToleratesTwoModerators(t *testing.T) {
	f := newListFx(t)
	ctx, repo, now := context.Background(), repository.NewReviews(f.appPool("")), time.Now()
	id := f.review(f.product, "PENDING", 5, now)
	audits := func(action string) int {
		return f.count(`SELECT count(*) FROM admin_audit_log WHERE entity_type = 'review' AND entity_id = $1 AND action = $2`, id, action)
	}
	publishedAt := func() (at time.Time) {
		if err := f.admin.QueryRow(ctx, `SELECT published_at FROM reviews WHERE id = $1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	var wg sync.WaitGroup
	changed := make(chan bool, 8)
	for range 8 { // two moderators, or eight: one change, one audit row
		wg.Go(func() {
			ok, err := repo.SetStatus(ctx, uuid.New(), id, "PUBLISHED")
			if err != nil {
				t.Error(err)
			}
			changed <- ok
		})
	}
	wg.Wait()
	close(changed)
	n := 0
	for ok := range changed {
		if ok {
			n++
		}
	}
	if n != 1 || audits("review.publish") != 1 {
		t.Fatalf("%d changes and %d audit rows, want 1 and 1", n, audits("review.publish"))
	}
	first := publishedAt()
	if ok, err := repo.SetStatus(ctx, uuid.New(), id, "REJECTED"); err != nil || !ok || audits("review.reject") != 1 {
		t.Errorf("reject: %v, %v, %d audit rows", ok, err, audits("review.reject"))
	}
	time.Sleep(5 * time.Millisecond)
	if ok, err := repo.SetStatus(ctx, uuid.New(), id, "PUBLISHED"); err != nil || !ok || !publishedAt().Equal(first) {
		t.Errorf("publish again: %v, %v, published_at %v, first %v", ok, err, publishedAt(), first)
	}
	if _, err := repo.SetStatus(ctx, uuid.New(), uuid.NewString(), "PUBLISHED"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown review: %v", err)
	}
	var before string
	if err := f.admin.QueryRow(ctx, `SELECT before::text FROM admin_audit_log WHERE entity_id = $1 AND action = 'review.reject'`, id).Scan(&before); err != nil || before != `{"status": "PUBLISHED"}` {
		t.Errorf("audit before = %q, %v (no text of the review belongs there)", before, err)
	}
}

func TestPublishedReviewsPageNewestFirstWithoutTheOthersAndThePendingQueueIsOldestFirst(t *testing.T) {
	f := newListFx(t)
	ctx, repo, now := context.Background(), repository.NewReviews(f.appPool("")), time.Now().Truncate(time.Microsecond)
	other := f.newProduct("ACTIVE", false, 1000)
	for range 25 { // one instant, so only the id tells them apart
		f.review(f.product, "PUBLISHED", 5, now)
	}
	f.review(f.product, "PENDING", 5, now)
	f.review(other, "PUBLISHED", 5, now)
	seen, sizes, token := map[string]bool{}, []int{}, ""
	for range 4 {
		page, next, err := repo.Published(ctx, f.product, 10, token)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page {
			if seen[r.ID] {
				t.Fatalf("review %s on two pages", r.ID)
			}
			seen[r.ID] = true
		}
		sizes = append(sizes, len(page))
		if token = next; token == "" {
			break
		}
	}
	if len(seen) != 25 || len(sizes) != 3 || sizes[0] != 10 || sizes[2] != 5 {
		t.Errorf("pages %v hold %d reviews, want 10, 10, 5", sizes, len(seen))
	}
	if _, _, err := repo.Published(ctx, f.product, 10, "garbage"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a bad token: %v", err)
	}

	old := f.review(other, "PENDING", 1, now.Add(-time.Hour))
	page, _, err := repo.Pending(ctx, 2, "")
	if err != nil || len(page) != 2 || page[0].ID != old || page[0].OrderID == "" {
		t.Errorf("the queue starts with %+v, %v, want the oldest", page, err)
	}
	var ids []string
	for token = ""; ; {
		var next string
		page, next, err = repo.Pending(ctx, 1, token)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page {
			ids = append(ids, r.ID)
		}
		if token = next; token == "" {
			break
		}
	}
	if len(ids) != 2 { // the two pending reviews, paged one at a time
		t.Errorf("the queue held %d, want 2: %v", len(ids), ids)
	}
}
