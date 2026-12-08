package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

const guest = "00000000-0000-7000-8000-0000000000c1"

func notes(m model.Merge) map[string]model.MergeOutcome {
	out := map[string]model.MergeOutcome{}
	for _, n := range m.Notes {
		out[n.SkuID] = n.Outcome
	}
	return out
}

func TestMergingAGuestCartAddsUpAndTwiceChangesNothing(t *testing.T) { // B5.2: A×2 + (A×1, B×1) → A×3, B×1
	svc, store, _ := fixture(model.Line{SkuID: sku, Qty: 1, UnitPriceSeen: 150_000}, model.Line{SkuID: sku2, Qty: 1, UnitPriceSeen: 80_000})
	in := []model.Line{{SkuID: sku, Qty: 2, UnitPriceSeen: 150_000}}
	for i, wantAlready := range []bool{false, true, true} {
		m, err := svc.Merge(context.Background(), user, guest, in)
		if err != nil || m.AlreadyMerged != wantAlready || len(m.Notes) != 0 {
			t.Fatalf("merge %d = %+v, %v", i, m, err)
		}
		got := map[string]int32{}
		for _, l := range store.lines {
			got[l.SkuID] = l.Qty
		}
		if got[sku] != 3 || got[sku2] != 1 || len(got) != 2 {
			t.Errorf("after merge %d: %v, want A×3 B×1", i, got)
		}
		if len(m.Lines) != 2 {
			t.Errorf("merge %d answered %d lines", i, len(m.Lines))
		}
	}
	// another account cannot replay the same guest cart either
	if m, err := svc.Merge(context.Background(), "00000000-0000-7000-9000-000000000002", guest, in); err != nil || !m.AlreadyMerged || store.lines[0].Qty+store.lines[1].Qty != 4 {
		t.Errorf("another user's merge of the same guest cart: %+v, %v, lines %v", m, err, store.lines)
	}
}

func TestMergeKeepsWhatCanBeMergedAndSaysWhatCouldNot(t *testing.T) {
	const gone, off, empty, capped, newOne = "00000000-0000-7000-8000-0000000000d1", "00000000-0000-7000-8000-0000000000d2", "00000000-0000-7000-8000-0000000000d3", "00000000-0000-7000-8000-0000000000d4", "00000000-0000-7000-8000-0000000000d5"
	svc, store, cat := fixture(model.Line{SkuID: capped, Qty: 1, UnitPriceSeen: 10}, model.Line{SkuID: sku2, Qty: 4, UnitPriceSeen: 80_000})
	cat.quotes[off] = model.Quote{Price: 10, Available: 5}                     // not for sale
	cat.quotes[empty] = model.Quote{Price: 10, Available: 0, Buyable: true}    // nothing in stock
	cat.quotes[capped] = model.Quote{Price: 10, Available: 3, Buyable: true}   // 1 + 5 wanted, 3 allowed
	cat.quotes[sku2] = model.Quote{Price: 80_000, Available: 2, Buyable: true} // stock fell below the 4 in the cart
	cat.quotes[newOne] = model.Quote{Price: 999, Available: 9, Buyable: true}  // the price moved since the browser saw it
	in := []model.Line{
		{SkuID: gone, Qty: 1, UnitPriceSeen: 10}, {SkuID: off, Qty: 1, UnitPriceSeen: 10}, {SkuID: empty, Qty: 1, UnitPriceSeen: 10},
		{SkuID: capped, Qty: 5, UnitPriceSeen: 10}, {SkuID: sku2, Qty: 1, UnitPriceSeen: 80_000}, {SkuID: newOne, Qty: 2, UnitPriceSeen: 500},
	}
	m, err := svc.Merge(context.Background(), user, guest, in)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]model.MergeOutcome{gone: model.MergeUnavailable, off: model.MergeUnavailable, empty: model.MergeOutOfStock, capped: model.MergeCapped, sku2: model.MergeCapped, newOne: model.MergePriceChanged}
	if got := notes(m); len(got) != len(want) {
		t.Errorf("notes = %v, want %v", got, want)
	} else {
		for k, v := range want {
			if got[k] != v {
				t.Errorf("note for %s = %v, want %v", k, got[k], v)
			}
		}
	}
	byID := map[string]model.Line{}
	for _, l := range store.lines {
		byID[l.SkuID] = l
	}
	if byID[capped].Qty != 3 || byID[sku2].Qty != 4 || byID[newOne] != (model.Line{SkuID: newOne, Qty: 2, UnitPriceSeen: 999}) || len(byID) != 3 {
		t.Errorf("lines = %v: want capped×3, B kept at 4, the moved-price line at today's price, nothing else", byID)
	}
}

func TestMergeRespectsTheLineLimitAndStillGrowsExistingLines(t *testing.T) {
	full := make([]model.Line, model.MaxLines)
	full[0] = model.Line{SkuID: sku, Qty: 1, UnitPriceSeen: 150_000}
	for i := 1; i < len(full); i++ {
		id := fmt.Sprintf("00000000-0000-7000-8000-%012d", i+500)
		full[i] = model.Line{SkuID: id, Qty: 1, UnitPriceSeen: 1}
	}
	svc, store, _ := fixture(full...)
	m, err := svc.Merge(context.Background(), user, guest, []model.Line{{SkuID: sku, Qty: 1, UnitPriceSeen: 150_000}, {SkuID: sku2, Qty: 1, UnitPriceSeen: 80_000}})
	if err != nil {
		t.Fatal(err)
	}
	if got := notes(m); len(got) != 1 || got[sku2] != model.MergeLimitReached {
		t.Errorf("notes = %v, want only %s dropped for the limit", got, sku2)
	}
	if len(store.lines) != model.MaxLines || !slices.ContainsFunc(store.lines, func(l model.Line) bool { return l.SkuID == sku && l.Qty == 2 }) {
		t.Errorf("%d lines, want %d with the existing line grown to 2", len(store.lines), model.MaxLines)
	}
}

func TestMergeFoldsARepeatedSkuIntoOneLineOfAtMost99(t *testing.T) {
	svc, store, cat := fixture()
	in := []model.Line{{SkuID: sku, Qty: 60, UnitPriceSeen: 150_000}, {SkuID: "00000000-0000-7000-8000-0000000000A1", Qty: 60, UnitPriceSeen: 150_000}}
	cat.quotes[sku] = model.Quote{Price: 150_000, Available: 99, Buyable: true}
	if _, err := svc.Merge(context.Background(), user, guest, in); err != nil {
		t.Fatal(err)
	}
	if len(store.lines) != 1 || store.lines[0].Qty != model.MaxQty {
		t.Errorf("lines = %v, want one line of %d", store.lines, model.MaxQty)
	}
}

func TestMergeRefusesOnlyABadGuestCartIdOrATooLongCart(t *testing.T) {
	tooMany := make([]model.Line, model.MaxMergeLines+1)
	for i := range tooMany {
		tooMany[i] = model.Line{SkuID: sku, Qty: 1, UnitPriceSeen: 1}
	}
	for name, tc := range map[string]struct {
		id    string
		lines []model.Line
	}{
		"a bad guest cart id": {"nope", []model.Line{{SkuID: sku, Qty: 1, UnitPriceSeen: 1}}},
		"101 lines":           {guest, tooMany},
	} {
		svc, store, cat := fixture()
		if _, err := svc.Merge(context.Background(), user, tc.id, tc.lines); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
		}
		if len(cat.asked) != 0 || len(store.merged) != 0 {
			t.Errorf("%s: reached catalog (%v) or the store (%v)", name, cat.asked, store.merged)
		}
	}
}

// Stale browser data must not keep the rest of the cart from merging: the bad line is a note.
func TestAStaleGuestLineIsANoteAndTheRestStillMerges(t *testing.T) {
	svc, store, _ := fixture()
	in := []model.Line{
		{SkuID: "x", Qty: 1, UnitPriceSeen: 1}, {SkuID: sku2, Qty: 0, UnitPriceSeen: 80_000}, {SkuID: sku2, Qty: 100, UnitPriceSeen: 80_000},
		{SkuID: sku2, Qty: 1, UnitPriceSeen: 0}, {SkuID: sku, Qty: 2, UnitPriceSeen: 150_000},
	}
	m, err := svc.Merge(context.Background(), user, guest, in)
	if err != nil || len(m.Notes) != 4 || len(store.lines) != 1 || store.lines[0].SkuID != sku || store.lines[0].Qty != 2 {
		t.Errorf("merge = %+v, %v, lines %v; want 4 notes and only the good line", m, err, store.lines)
	}
	if m.AlreadyMerged {
		t.Error("a first merge is not already merged")
	}
	if again, err := svc.Merge(context.Background(), user, guest, in); err != nil || !again.AlreadyMerged || len(again.Notes) != 0 {
		t.Errorf("sent again: %+v, %v; want already merged and no notes", again, err)
	}
}

// The price signal of the units already in the cart must survive a merge that rewrites their price.
func TestMergingOntoALineBoughtAtAnOldPriceSaysSo(t *testing.T) {
	svc, store, cat := fixture(model.Line{SkuID: sku, Qty: 2, UnitPriceSeen: 100_000})
	cat.quotes[sku] = model.Quote{Price: 150_000, Available: 10, Buyable: true}
	m, err := svc.Merge(context.Background(), user, guest, []model.Line{{SkuID: sku, Qty: 1, UnitPriceSeen: 150_000}}) // the browser has the new price
	if err != nil || notes(m)[sku] != model.MergePriceChanged || store.lines[0].Qty != 3 || store.lines[0].UnitPriceSeen != 150_000 {
		t.Errorf("merge = %+v, %v, lines %v; want a PRICE_CHANGED note and 3 units at the price now", m, err, store.lines)
	}
}

// If catalog cannot be asked nothing is merged, and the guest cart id is not used up: the retry works.
func TestAFailedMergeDoesNotUseUpTheGuestCartId(t *testing.T) {
	svc, store, cat := fixture()
	cat.err = model.ErrUnavailable
	in := []model.Line{{SkuID: sku, Qty: 1, UnitPriceSeen: 150_000}}
	if _, err := svc.Merge(context.Background(), user, guest, in); !errors.Is(err, model.ErrUnavailable) || len(store.merged) != 0 {
		t.Fatalf("err = %v, merged ids %v", err, store.merged)
	}
	cat.err = nil
	if m, err := svc.Merge(context.Background(), user, guest, in); err != nil || m.AlreadyMerged || len(store.lines) != 1 {
		t.Errorf("the retry: %+v, %v, lines %v", m, err, store.lines)
	}
}
