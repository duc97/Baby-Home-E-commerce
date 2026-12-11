package graph_test

import (
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

func TestTheRatingsOfAListAreOneCallAndAProductNeverRatedIsNull(t *testing.T) {
	defer graph.SetBatchWait(250 * time.Millisecond)() // all 20 keys arrive before the batch fires, however slow the machine
	f := &fake{product: formula, page: page(20), ratings: map[string]*model.RatingSummary{"p0": {Average: 4.3, Count: 3000}}}

	resp, _ := run(t, f, `{ products(locale: VI, first: 20) { nodes { id rating { average count } } } }`)

	if len(resp.Errors) != 0 || !strings.Contains(string(resp.Data["products"]), `"rating":{"average":4.3,"count":3000}`) || !strings.Contains(string(resp.Data["products"]), `"rating":null`) {
		t.Fatalf("response = %+v %s", resp.Errors, resp.Data["products"])
	}
	if len(f.ratingIDs) != 1 || len(f.ratingIDs[0]) != 20 {
		t.Errorf("rating batches %v, want one of 20", f.ratingIDs)
	}
}

func TestAProductsImagesAreURLsUnderTheMediaBaseAndEmptyWhenItHasNone(t *testing.T) {
	f := &fake{product: formula, page: page(2), images: map[string][]string{"p0": {"products/p0/a.jpg", "products/p0/b.jpg"}}}

	resp, _ := run(t, f, `{ products(locale: VI, first: 2) { nodes { id images } } }`)

	got := string(resp.Data["products"])
	if len(resp.Errors) != 0 || !strings.Contains(got, `"images":["/media/products/p0/a.jpg","/media/products/p0/b.jpg"]`) || !strings.Contains(got, `"images":[]`) {
		t.Fatalf("response = %+v %s", resp.Errors, got)
	}
}

func TestAProductsReviewsAreReadForThatProductAndAPageOutsideOneToFiftyIsRefused(t *testing.T) {
	published := "2026-11-06T03:00:00Z"
	f := &fake{product: formula, page: page(1), reviews: &model.ReviewConnection{
		Nodes: []*model.Review{{ID: "r1", DisplayName: "Ngọc A.", Rating: 5, Body: "tốt", PublishedAt: published}}, PageInfo: &model.PageInfo{HasNextPage: true}}}

	resp, _ := run(t, f, `{ products(locale: VI, first: 1) { nodes { reviews(after: "t") { nodes { id displayName rating body publishedAt } pageInfo { hasNextPage } } } } }`)

	if len(resp.Errors) != 0 || f.reviewsFirst != 10 || f.reviewsAfter != "t" || f.reviewsFor == "" || // first defaults to 10
		!strings.Contains(string(resp.Data["products"]), `"displayName":"Ngọc A."`) || !strings.Contains(string(resp.Data["products"]), `"publishedAt":"`+published+`"`) {
		t.Fatalf("response = %+v %s, asked %q %d %q", resp.Errors, resp.Data["products"], f.reviewsFor, f.reviewsFirst, f.reviewsAfter)
	}
	for _, first := range []string{"0", "-1", "51"} {
		f.reviewsFirst = 0
		if resp, _ := run(t, f, `{ products(locale: VI, first: 1) { nodes { reviews(first: `+first+`) { nodes { id } } } } }`); code(resp) != "BAD_USER_INPUT" || f.reviewsFirst != 0 {
			t.Errorf("first %s: %+v", first, resp.Errors)
		}
	}
}

func TestReviewsInsideAListAreAsDearAsTheListTimesThePage(t *testing.T) {
	f := &fake{product: formula, page: page(1)}

	resp, _ := run(t, f, `{ products(locale: VI, first: 100) { nodes { reviews(first: 50) { nodes { id } } } } }`)

	if code(resp) != "COMPLEXITY_LIMIT_EXCEEDED" && code(resp) != "BAD_USER_INPUT" || f.reviewsFirst != 0 {
		t.Errorf("100 products x 50 reviews each: %+v (asked %d)", resp.Errors, f.reviewsFirst)
	}
}

func TestOneReviewPerProductOfALongListIsStillRefused(t *testing.T) { // each product's reviews are a call of their own
	f := &fake{product: formula, page: page(1)}

	resp, _ := run(t, f, `{ products(locale: VI, first: 100) { nodes { reviews(first: 1) { nodes { id displayName rating body publishedAt } } } } }`)

	if code(resp) != "COMPLEXITY_LIMIT_EXCEEDED" && code(resp) != "BAD_USER_INPUT" || f.reviewsFirst != 0 {
		t.Errorf("100 products x 1 review each: %+v (asked %d)", resp.Errors, f.reviewsFirst)
	}
}
