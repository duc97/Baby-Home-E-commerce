package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
)

// RecordCOD records a carrier's COD statement (order checks the rest of it: carrier, dates, bounds, that each order is a
// delivered COD order). OVERPAID orders are logged: nobody refunds them until a person does.
func (p *Payment) RecordCOD(ctx context.Context, s model.CODStatement) (model.CODResult, error) {
	var sum int64
	seen := map[string]bool{}
	for _, l := range s.Lines {
		if !canonical(l.OrderID) || l.Amount < 0 || seen[l.OrderID] {
			return model.CODResult{}, fmt.Errorf("%w: line", model.ErrInvalidArgument)
		}
		seen[l.OrderID] = true
		sum += l.Amount
	}
	if !canonical(s.Staff) || len(s.Lines) == 0 || sum != s.Total {
		return model.CODResult{}, fmt.Errorf("%w: staff, lines or total", model.ErrInvalidArgument)
	}
	res, err := p.store.RecordCOD(ctx, s)
	for _, o := range res.Orders {
		if o.Outcome == model.CODOverpaid {
			slog.ErrorContext(ctx, "cod overpaid: refund by hand", "order_id", o.OrderID, "expected", o.Expected, "settled", o.Settled)
		}
	}
	return res, err
}
