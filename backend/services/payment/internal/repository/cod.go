package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/repository/sqlcdb"
)

// RecordCOD stores the carrier's statement and settles each of its orders against everything the statements say for it,
// in one transaction. The same carrier and reference again with the same content is model.Result{Already}; with other
// content model.ErrStatementConflict. An order with no COD payment is model.ErrNotFound and nothing is stored.
func (r *Payment) RecordCOD(ctx context.Context, s model.CODStatement) (res model.CODResult, err error) {
	lines := slices.Clone(s.Lines)
	slices.SortFunc(lines, func(a, b model.CODLine) int { return strings.Compare(a.OrderID, b.OrderID) })
	ids, amounts := make([]string, len(lines)), make([]int64, len(lines))
	for i, l := range lines {
		ids[i], amounts[i] = l.OrderID, l.Amount
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		res = model.CODResult{ID: newID()}
		n, err := q.InsertCODSettlement(ctx, sqlcdb.InsertCODSettlementParams{ID: res.ID, Carrier: s.Carrier, StatementRef: s.Ref, PeriodStart: s.Start, PeriodEnd: s.End, TotalAmount: s.Total})
		if err != nil {
			return fmt.Errorf("insert cod settlement: %w", err)
		}
		if n == 0 { // sent before: the same statement, or a different one under the same reference
			old, err := q.CODSettlementByRef(ctx, sqlcdb.CODSettlementByRefParams{Carrier: s.Carrier, StatementRef: s.Ref})
			if err != nil {
				return fmt.Errorf("read cod settlement: %w", err)
			}
			if old.PeriodStart != s.Start || old.PeriodEnd != s.End || old.TotalAmount != s.Total || !slices.Equal(old.OrderIds, ids) || !slices.Equal(old.Amounts, amounts) {
				return model.ErrStatementConflict
			}
			res = model.CODResult{ID: old.ID, Already: true}
			return nil
		}
		locked, err := q.LockCODPayments(ctx, ids)
		if err != nil {
			return fmt.Errorf("lock cod payments: %w", err)
		}
		if len(locked) != len(ids) {
			return fmt.Errorf("%w: %d of %d orders have a COD payment", model.ErrNotFound, len(locked), len(ids))
		}
		if err := q.InsertCODLines(ctx, sqlcdb.InsertCODLinesParams{SettlementID: res.ID, OrderIds: ids, Amounts: amounts}); err != nil {
			return fmt.Errorf("insert cod lines: %w", err)
		}
		settled, err := q.SettledCOD(ctx, ids)
		if err != nil {
			return fmt.Errorf("sum cod lines: %w", err)
		}
		sum := map[string]int64{}
		for _, row := range settled {
			sum[row.OrderID] = row.Settled
		}
		var collect []string
		count := map[string]int{}
		for _, p := range locked {
			o := model.CODOrder{OrderID: p.OrderID, Expected: p.Amount, Settled: sum[p.OrderID], Outcome: model.CODOverpaid}
			switch {
			case o.Settled < o.Expected:
				o.Outcome = model.CODShort
			case o.Settled == o.Expected && p.Status == "PENDING_COD":
				o.Outcome = model.CODCollected
				collect = append(collect, p.ID)
			case o.Settled == o.Expected && p.Status == "COD_COLLECTED":
				o.Outcome = model.CODCollected
			}
			count[o.Outcome]++
			res.Orders = append(res.Orders, o)
		}
		if err := q.CollectCOD(ctx, collect); err != nil {
			return fmt.Errorf("collect cod: %w", err)
		}
		after, _ := json.Marshal(map[string]any{"carrier": s.Carrier, "ref": s.Ref, "lines": len(lines), "total": s.Total, "outcomes": count})
		return audit.Append(ctx, tx, audit.Entry{Actor: uuid.MustParse(s.Staff), Action: "cod_statement.import", EntityType: "cod_settlement", EntityID: res.ID, After: after})
	})
	if err != nil {
		return model.CODResult{}, err
	}
	return res, nil
}
