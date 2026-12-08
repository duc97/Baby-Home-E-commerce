package cart

import (
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

func cartModel(c *cartv1.Cart) *model.Cart {
	lines := make([]*model.CartLine, len(c.GetLines()))
	for i, l := range c.GetLines() {
		line := &model.CartLine{
			SkuID: l.GetSkuId(), Qty: int(l.GetQty()), UnitPriceSeen: l.GetUnitPriceSeenVnd(),
			AvailableQty: int(l.GetAvailableQty()), Buyable: l.GetBuyable(), ProductID: l.GetProductId(),
		}
		if p := l.GetUnitPriceVnd(); p > 0 { // 0: catalog does not know the SKU any more
			line.UnitPrice = &p
		}
		lines[i] = line
	}
	return &model.Cart{Lines: lines}
}

// payload is the cart after the change and, when it was refused, the one user error that says why.
func payload(ch *cartv1.CartChange) *model.CartPayload {
	out := &model.CartPayload{Cart: cartModel(ch.GetCart()), UserErrors: []*model.CartUserError{}}
	switch ch.GetRefusal() {
	case cartv1.Refusal_REFUSAL_PRICE_CHANGED:
		p := ch.GetCurrentPriceVnd()
		out.UserErrors = append(out.UserErrors, &model.CartUserError{Code: model.CartUserErrorCodePriceChanged,
			Field: []string{"expectedUnitPrice"}, Message: "the price changed", CurrentPrice: &p})
	case cartv1.Refusal_REFUSAL_OUT_OF_STOCK:
		n := int(ch.GetAvailableQty())
		out.UserErrors = append(out.UserErrors, &model.CartUserError{Code: model.CartUserErrorCodeOutOfStock,
			Field: []string{"qty"}, Message: "not enough in stock", AvailableQty: &n})
	case cartv1.Refusal_REFUSAL_SKU_UNAVAILABLE:
		out.UserErrors = append(out.UserErrors, &model.CartUserError{Code: model.CartUserErrorCodeSkuUnavailable,
			Field: []string{"skuId"}, Message: "not for sale"})
	case cartv1.Refusal_REFUSAL_LIMIT_REACHED:
		out.UserErrors = append(out.UserErrors, &model.CartUserError{Code: model.CartUserErrorCodeLimitReached, Message: "the cart is full"})
	case cartv1.Refusal_REFUSAL_UNSPECIFIED:
	}
	return out
}

var outcomes = map[cartv1.MergeOutcome]model.MergeOutcome{
	cartv1.MergeOutcome_MERGE_OUTCOME_UNAVAILABLE:   model.MergeOutcomeUnavailable,
	cartv1.MergeOutcome_MERGE_OUTCOME_OUT_OF_STOCK:  model.MergeOutcomeOutOfStock,
	cartv1.MergeOutcome_MERGE_OUTCOME_LIMIT_REACHED: model.MergeOutcomeLimitReached,
	cartv1.MergeOutcome_MERGE_OUTCOME_CAPPED:        model.MergeOutcomeCapped,
	cartv1.MergeOutcome_MERGE_OUTCOME_PRICE_CHANGED: model.MergeOutcomePriceChanged,
}

func mergeModel(m *cartv1.MergeCartResponse) *model.MergeCartPayload {
	notes := make([]*model.MergeNote, 0, len(m.GetNotes()))
	for _, n := range m.GetNotes() {
		if o, ok := outcomes[n.GetOutcome()]; ok { // an outcome from a newer cart is not shown, not guessed
			notes = append(notes, &model.MergeNote{SkuID: n.GetSkuId(), Outcome: o})
		}
	}
	return &model.MergeCartPayload{Cart: cartModel(m.GetCart()), AlreadyMerged: m.GetAlreadyMerged(), Notes: notes}
}
