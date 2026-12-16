// Package loyalty holds the numbers and the pure rules of the points programme (docs/database-design.html §5.4). The
// numbers are code, not config: changing one is a reviewed change.
package loyalty

import "github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"

// Per, Value and Months: a shopper earns one point for every Per VND paid on the lines that may earn, a point takes Value
// VND off an order, and a lot of points is good for Months months. MaxShare is the part of a line's price, in percent,
// that vouchers and points together may take off (Decree 81/2018 art. 6, to be confirmed by legal).
const (
	Per      = 1000
	Value    = 10
	Months   = 12
	MaxShare = 50
)

// Caps is what points may still take off each line: nothing from a restricted, gift or flash-sale line, and no more than
// MaxShare percent of the line together with its voucher share.
func Caps(lines []model.OrderLine) []int64 {
	caps := make([]int64, len(lines))
	for i, l := range lines {
		if !l.Restricted && !l.Gift && l.FlashSaleID == "" {
			caps[i] = max(0, l.Price*int64(l.Qty)*MaxShare/100-l.Voucher)
		}
	}
	return caps
}
