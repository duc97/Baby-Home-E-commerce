package service

import "github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"

// priced decides the price of a line: what it is charged and the flash sale whose quota it takes ("" for none), or the
// refusal and the price to send instead. At a flash sale the shopper may send the sale price (the line takes quota) or the
// regular price (it never does), so a sold-out sale ends in a regular-price order, not a chase. The sale counts only while
// order knows it running at this very price (t); the terms are read without a lock, so Place has the last word.
func priced(q model.Quote, t model.FlashTerms, known bool, l model.Line) (price int64, sale string, ref model.Refusal, current int64) {
	if q.FlashSaleID == "" {
		if l.ExpectedPrice != q.Price {
			return 0, "", model.RefusalPriceChanged, q.Price
		}
		return q.Price, "", model.RefusalNone, 0
	}
	flash := known && t.SalePrice == q.Price
	current = q.Regular
	if flash && t.Remaining > 0 {
		current = q.Price
	}
	switch {
	case l.ExpectedPrice == q.Regular:
		return q.Regular, "", model.RefusalNone, 0
	case l.ExpectedPrice != q.Price || !flash:
		return 0, "", model.RefusalPriceChanged, current
	case t.Bought+int64(l.Qty) > t.PerUserLimit:
		return 0, "", model.RefusalPurchaseLimit, q.Regular
	case int64(l.Qty) > t.Remaining:
		return 0, "", model.RefusalPriceChanged, q.Regular
	}
	return q.Price, q.FlashSaleID, model.RefusalNone, 0
}
