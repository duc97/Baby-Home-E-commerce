package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/service"
)

type fakeOrders struct {
	err   error
	token string
	calls int
}

func (f *fakeOrders) CheckPurchase(_ context.Context, token, _, _ string) error {
	f.calls, f.token = f.calls+1, token
	return f.err
}

type fakeReviewStore struct {
	service.ReviewStore // the reads and the moderation are tested below, through their own fake
	got                 model.Review
	user                string
	created             bool
	writes              int
}

func (f *fakeReviewStore) Insert(_ context.Context, _, userID string, r model.Review) (bool, error) {
	f.writes, f.got, f.user = f.writes+1, r, userID
	return f.created, nil
}

func review() model.Review {
	return model.Review{OrderID: uuid.NewString(), ProductID: uuid.NewString(), Rating: 5, Body: "Dùng rất tốt", DisplayName: "Ngọc A."}
}

func TestAReviewIsCheckedWithTheShoppersTokenCleanedAndWritten(t *testing.T) {
	orders, store := &fakeOrders{}, &fakeReviewStore{created: true}
	in := review()
	in.DisplayName, in.Body = "  Ngọc A.  ", "  Tốt\nlắm  "
	id, err := service.NewReviews(store, orders).Create(context.Background(), "u1", "the-token", in)
	if err != nil || id == "" || orders.token != "the-token" || store.user != "u1" || store.got.DisplayName != "Ngọc A." || store.got.Body != "Tốt\nlắm" {
		t.Errorf("id %q, %v, token %q, wrote %+v for %q", id, err, orders.token, store.got, store.user)
	}
}

func TestARefusalWritesNothingAndOrderBeingDownIsNotARefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		orderErr error
		created  bool
		want     error
	}{
		"not purchased":    {model.ErrNotFound, true, model.ErrNotPurchased},
		"already reviewed": {nil, false, model.ErrAlreadyReviewed},
		"order down":       {model.ErrRetryable, true, model.ErrRetryable},
		"token refused":    {model.ErrUnauthenticated, true, model.ErrUnauthenticated},
	} {
		store := &fakeReviewStore{created: tc.created}
		_, err := service.NewReviews(store, &fakeOrders{err: tc.orderErr}).Create(context.Background(), "u1", "t", review())
		if !errors.Is(err, tc.want) || (tc.orderErr != nil && store.writes != 0) {
			t.Errorf("%s: %v, %d writes", name, err, store.writes)
		}
	}
}

func TestATextPostgresWouldRefuseOrCountDifferentlyIsRefusedHereOrNormalised(t *testing.T) {
	nfd := strings.Repeat("ệ", 4000) // "ệ" typed as three code points: 4000 characters, 12000 runes before NFC
	for name, tc := range map[string]struct {
		mod func(*model.Review)
		ok  bool
	}{
		"a NUL byte":              {func(r *model.Review) { r.Body = "a\x00b" }, false},
		"a control character":     {func(r *model.Review) { r.Body = "a\x07b" }, false},
		"a carriage return":       {func(r *model.Review) { r.Body = "a\r\nb" }, false},
		"a bidi override":         {func(r *model.Review) { r.DisplayName = "An" + string(rune(0x202e)) + "B" }, false},
		"invalid UTF-8":           {func(r *model.Review) { r.Body = "a\xffb" }, false},
		"4001 characters":         {func(r *model.Review) { r.Body = strings.Repeat("a", 4001) }, false},
		"4000 decomposed letters": {func(r *model.Review) { r.Body = nfd }, true},
		"an empty body":           {func(r *model.Review) { r.Body = "" }, true},
		"an empty name":           {func(r *model.Review) { r.DisplayName = "  " }, false},
		"a newline in the name":   {func(r *model.Review) { r.DisplayName = "A\nB" }, false},
		"a 61 character name":     {func(r *model.Review) { r.DisplayName = strings.Repeat("a", 61) }, false},
		"rating 0":                {func(r *model.Review) { r.Rating = 0 }, false},
		"rating 6":                {func(r *model.Review) { r.Rating = 6 }, false},
		"a bad order id":          {func(r *model.Review) { r.OrderID = "x" }, false},
		"a bad product id":        {func(r *model.Review) { r.ProductID = strings.ToUpper(uuid.NewString()) }, false},
	} {
		orders, store := &fakeOrders{}, &fakeReviewStore{created: true}
		r := review()
		tc.mod(&r)
		_, err := service.NewReviews(store, orders).Create(context.Background(), "u1", "t", r)
		if tc.ok != (err == nil) || !tc.ok && (!errors.Is(err, model.ErrInvalidArgument) || orders.calls != 0 || store.writes != 0) {
			t.Errorf("%s: %v (%d calls to order, %d writes)", name, err, orders.calls, store.writes)
		}
		if tc.ok && name == "4000 decomposed letters" && strings.Contains(store.got.Body, "̣") {
			t.Error("the body was not normalised to NFC")
		}
	}
}

type readStore struct {
	service.ReviewStore
	size    int32
	id, set string
	calls   int
	changed bool
}

func (s *readStore) Ratings(context.Context, []string) ([]model.ProductRating, error) {
	s.calls++
	return nil, nil
}

func (s *readStore) Published(_ context.Context, _ string, size int32, _ string) ([]model.PublishedReview, string, error) {
	s.calls, s.size = s.calls+1, size
	return nil, "", nil
}

func (s *readStore) SetStatus(_ context.Context, _ uuid.UUID, id, status string) (bool, error) {
	s.calls, s.id, s.set = s.calls+1, id, status
	return s.changed, nil
}

func TestTheReadsAndTheDecisionAreCheckedBeforeTheDatabaseSeesThem(t *testing.T) {
	st := &readStore{changed: true}
	r := service.NewReviews(st, &fakeOrders{})
	ctx, id := context.Background(), uuid.NewString()
	for name, err := range map[string]error{
		"101 ratings":          second(r.Ratings(ctx, make([]string, 101))),
		"a bad rating id":      second(r.Ratings(ctx, []string{"x"})),
		"page size 51":         third(r.List(ctx, id, 51, "")),
		"a negative page size": third(r.List(ctx, id, -1, "")),
		"a bad product id":     third(r.List(ctx, "x", 10, "")),
		"a bad review id":      second(r.SetStatus(ctx, uuid.New(), "x", "PUBLISHED")),
		"back to pending":      second(r.SetStatus(ctx, uuid.New(), id, "PENDING")),
		"a made-up status":     second(r.SetStatus(ctx, uuid.New(), id, "published")),
		"an empty status":      second(r.SetStatus(ctx, uuid.New(), id, "")),
	} {
		if !errors.Is(err, model.ErrInvalidArgument) || st.calls != 0 {
			t.Errorf("%s: %v, %d calls", name, err, st.calls)
		}
	}
	if _, _, err := r.List(ctx, id, 0, ""); err != nil || st.size != 10 { // 0 is the default
		t.Errorf("default page: %v, size %d", err, st.size)
	}
	if changed, err := r.SetStatus(ctx, uuid.New(), id, "REJECTED"); err != nil || !changed || st.id != id || st.set != "REJECTED" {
		t.Errorf("reject: %v, %v, %q %q", changed, err, st.id, st.set)
	}
}

func second[A, B any](_ A, b B) B        { return b }
func third[A, B, C any](_ A, _ B, c C) C { return c }
