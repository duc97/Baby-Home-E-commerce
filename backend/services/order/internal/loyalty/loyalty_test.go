package loyalty_test

import (
	"slices"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/loyalty"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

func TestPointsMayTakeHalfALineAndNothingFromTheRest(t *testing.T) {
	got := loyalty.Caps([]model.OrderLine{
		{Price: 1000, Qty: 2},                       // half of 2000
		{Price: 1000, Qty: 1, Voucher: 300},         // half, less the voucher's share
		{Price: 1000, Qty: 1, Voucher: 600},         // the voucher already took more than half
		{Price: 999, Qty: 1},                        // rounds down
		{Price: 1000, Qty: 1, Restricted: true},     // infant formula
		{Price: 0, Qty: 1, Gift: true},              // a gift
		{Price: 700, Qty: 1, FlashSaleID: "a-sale"}, // a flash sale
	})
	if want := []int64{1000, 200, 0, 499, 0, 0, 0}; !slices.Equal(got, want) {
		t.Errorf("caps %v, want %v", got, want)
	}
}
