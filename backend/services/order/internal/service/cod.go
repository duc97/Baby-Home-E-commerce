package service

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

const (
	maxCODLines  = 1000
	maxCODAmount = 100_000_000
	maxCODPeriod = 92 * 24 * time.Hour
	codWindow    = 1000 // the aging job's cap: more than this and it says so
	codEvery     = 24 * time.Hour
)

var (
	statementRefRE = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,64}$`)
	vietnam        = time.FixedZone("ICT", 7*3600) // the carriers' statements are dated in Vietnam
)

// ImportCODStatement records a carrier's COD statement: every line must be the live waybill of a delivered COD order,
// else nothing is recorded and the lines that are not are returned as Rejected. Payment adds the cash up per order.
func (o *Order) ImportCODStatement(ctx context.Context, staff uuid.UUID, st model.CODStatement) (model.CODImport, error) {
	start, serr := time.Parse(time.DateOnly, st.Start)
	end, eerr := time.Parse(time.DateOnly, st.End)
	var sum int64
	for _, l := range st.Lines {
		sum += l.Amount
	}
	switch {
	case !carriers[st.Carrier]:
		return model.CODImport{}, invalid("carrier")
	case !statementRefRE.MatchString(st.Ref):
		return model.CODImport{}, invalid("statement_ref")
	case serr != nil || eerr != nil || end.Before(start) || end.Sub(start) > maxCODPeriod || st.End > time.Now().In(vietnam).Format(time.DateOnly):
		return model.CODImport{}, invalid("period")
	case len(st.Lines) < 1 || len(st.Lines) > maxCODLines:
		return model.CODImport{}, invalid("lines")
	}
	codes, seen := make([]string, len(st.Lines)), map[string]bool{}
	for i, l := range st.Lines {
		st.Lines[i].Tracking = strings.ToUpper(l.Tracking)
		codes[i] = st.Lines[i].Tracking
		if !trackingRE.MatchString(codes[i]) || l.Amount < 1 || l.Amount > maxCODAmount {
			return model.CODImport{}, invalid("line")
		}
	}
	if sum != st.Total {
		return model.CODImport{}, invalid("total_amount")
	}
	rows, err := o.store.CODOrders(ctx, st.Carrier, codes)
	if err != nil {
		return model.CODImport{}, err
	}
	byCode := map[string]model.CODRow{}
	for _, r := range rows {
		byCode[r.Tracking] = r
	}
	var out model.CODImport
	var lines []model.CODLine
	for _, l := range st.Lines {
		r, ok := byCode[l.Tracking]
		switch {
		case seen[l.Tracking]:
			out.Rejected = append(out.Rejected, model.CODRejected{Tracking: l.Tracking, Problem: "DUPLICATE_LINE"})
		case !ok:
			out.Rejected = append(out.Rejected, model.CODRejected{Tracking: l.Tracking, Problem: "UNKNOWN_TRACKING"})
		case r.Method != "COD":
			out.Rejected = append(out.Rejected, model.CODRejected{Tracking: l.Tracking, Problem: "NOT_COD"})
		case r.Status != model.Delivered: // DELIVERED is final, so reading it without a lock is safe; a way out of it (returns) must revisit this
			out.Rejected = append(out.Rejected, model.CODRejected{Tracking: l.Tracking, Problem: "NOT_DELIVERED"})
		default:
			lines = append(lines, model.CODLine{OrderID: r.OrderID, Amount: l.Amount})
		}
		seen[l.Tracking] = true
	}
	if len(out.Rejected) > 0 {
		return out, nil
	}
	rec, err := o.payments.RecordCOD(ctx, staff.String(), st, lines)
	if err != nil {
		return model.CODImport{}, err
	}
	number := map[string]string{}
	for _, r := range rows {
		number[r.OrderID] = r.Number
	}
	out.ID, out.Already = rec.ID, rec.Already
	for _, c := range rec.Orders {
		sf := model.CODShortfall{Number: number[c.OrderID], Expected: c.Expected, Settled: c.Settled}
		switch c.Outcome {
		case "COLLECTED":
			out.Collected = append(out.Collected, sf.Number)
		case "SHORT":
			out.Short = append(out.Short, sf)
		default:
			out.Overpaid = append(out.Overpaid, sf)
		}
	}
	return out, nil
}

// RunCODAging checks the COD orders delivered more than 7 days ago (and less than 90) for cash still not collected, now
// and then daily until ctx is cancelled, and logs the ones that are in one ERROR (a person must chase the carrier).
func (o *Order) RunCODAging(ctx context.Context) {
	tick := time.NewTicker(codEvery)
	defer tick.Stop()
	for {
		o.checkCOD(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// checkCOD asks payment about each order: one RPC per order, which is fine while the window is a few hundred orders.
func (o *Order) checkCOD(ctx context.Context) {
	ids, numbers, err := o.store.DeliveredCOD(ctx)
	if err != nil {
		if ctx.Err() == nil {
			o.log.WarnContext(ctx, "cod aging failed", "error", err)
		}
		return
	}
	if len(ids) > codWindow {
		ids, numbers = ids[:codWindow], numbers[:codWindow]
		o.log.WarnContext(ctx, "cod aging window is full: the oldest orders were checked, the rest were not")
	}
	var open []string
	failed := 0
	for i, id := range ids {
		if ctx.Err() != nil { // shutting down: the next run asks again
			return
		}
		switch p, err := o.payments.Of(ctx, id); {
		case err != nil: // not knowing is not "not collected"
			failed++
		case p.Status == "PENDING_COD":
			open = append(open, numbers[i])
		}
	}
	if len(open) > 0 {
		o.log.ErrorContext(ctx, "cod cash not collected 7 days after delivery", "checked", len(ids), "uncollected", len(open), "failed", failed, "orders", open[:min(len(open), 50)])
	} else if failed > 0 {
		o.log.WarnContext(ctx, "cod aging could not ask payment about some orders", "checked", len(ids), "failed", failed)
	}
}
