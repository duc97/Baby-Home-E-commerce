// Package repository is order's Postgres access; only it may import the sqlc-generated package.
package repository

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/loyalty"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/repository/sqlcdb"
)

// Order keeps orders and their Idempotency-Keys (docs/database-design.html §5.1).
type Order struct {
	pool *pgxpool.Pool // not a DBTX: transactions are begun here
	q    *sqlcdb.Queries
}

// NewOrder uses the pool.
func NewOrder(pool *pgxpool.Pool) *Order { return &Order{pool: pool, q: sqlcdb.New(pool)} }

// Claim takes the shopper's key for a request whose canonical hash is hash, as a statement of its
// own (see queries/order.sql). A key held by a request that has run out of time is taken over and keeps
// its order id; orderID is used only by the first holder.
func (r *Order) Claim(ctx context.Context, userID, key string, hash []byte, orderID string) (model.Claim, error) {
	for range 2 { // the second round is for a key deleted between the two statements
		row, err := r.q.ClaimKey(ctx, sqlcdb.ClaimKeyParams{UserID: userID, Key: key, RequestHash: hash, OrderID: orderID})
		if err == nil {
			return model.Claim{State: model.Owned, OrderID: row.OrderID, Version: row.LockVersion}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return model.Claim{}, fmt.Errorf("claim key: %w", err)
		}
		k, err := r.q.GetKey(ctx, sqlcdb.GetKeyParams{UserID: userID, Key: key})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return model.Claim{}, fmt.Errorf("get key: %w", err)
		}
		switch {
		case !bytes.Equal(k.RequestHash, hash):
			return model.Claim{State: model.Reused}, nil
		case k.Status != "COMPLETED":
			return model.Claim{State: model.InProgress}, nil
		}
		c := model.Claim{State: model.Completed}
		if err := json.Unmarshal(k.Response, &c.Result); err != nil {
			return model.Claim{}, fmt.Errorf("stored response: %w", err)
		}
		return c, nil
	}
	return model.Claim{}, fmt.Errorf("claim key: %w", model.ErrUnavailable)
}

// Unlock lets the next request take the key over at once (the holder met a failure it cannot judge).
func (r *Order) Unlock(ctx context.Context, userID, key string, version int32) error {
	_, err := r.q.UnlockKey(ctx, sqlcdb.UnlockKeyParams{UserID: userID, Key: key, LockVersion: version})
	return wrap("unlock key", err)
}

// Drop deletes the key of a request that was refused: the shopper may send it again after fixing what was wrong.
func (r *Order) Drop(ctx context.Context, userID, key string, version int32) error {
	_, err := r.q.DropKey(ctx, sqlcdb.DropKeyParams{UserID: userID, Key: key, LockVersion: version})
	return wrap("drop key", err)
}

// Complete keeps the answer for the key; model.ErrFenced when another request has taken the key since.
func (r *Order) Complete(ctx context.Context, userID, key string, version int32, res model.Result) error {
	answer, err := json.Marshal(res)
	if err != nil {
		return err
	}
	n, err := r.q.CompleteKey(ctx, sqlcdb.CompleteKeyParams{UserID: userID, Key: key, LockVersion: version, Response: answer})
	if err == nil && n == 0 {
		return model.ErrFenced
	}
	return wrap("complete key", err)
}

// DeleteOldKeys removes the keys of requests older than 24 hours and returns how many.
func (r *Order) DeleteOldKeys(ctx context.Context) (int64, error) {
	n, err := r.q.DeleteOldKeys(ctx)
	return n, wrap("delete old keys", err)
}

// DeleteUserData is what an account's deletion does here, inside the consumer's transaction: the
// orders and the redemptions stay (accounting) without the person, and the keys, the vouchers given to them, their
// use counts and their flash-sale purchases go. The locks are taken in the order of Settle: orders first.
func (r *Order) DeleteUserData(ctx context.Context, tx pgx.Tx, userID string) error {
	q := r.q.WithTx(tx)
	if err := q.ForgetUserOrders(ctx, userID); err != nil {
		return fmt.Errorf("forget orders: %w", err)
	}
	if err := q.ForgetUserRedemptions(ctx, userID); err != nil {
		return fmt.Errorf("forget redemptions: %w", err)
	}
	if err := q.DeleteUserFlashPurchases(ctx, userID); err != nil {
		return fmt.Errorf("delete flash purchases: %w", err)
	}
	if err := q.DeleteUserVouchers(ctx, userID); err != nil {
		return fmt.Errorf("delete voucher data: %w", err)
	}
	if _, err := q.HoldLoyaltyAccount(ctx, userID); err != nil && !errors.Is(err, pgx.ErrNoRows) { // the account first, as every change of points does
		return fmt.Errorf("lock points account: %w", err)
	}
	if err := q.DeleteUserLoyalty(ctx, userID); err != nil {
		return fmt.Errorf("delete points: %w", err)
	}
	return wrap("delete keys", q.DeleteUserKeys(ctx, userID))
}

// Order returns the order with its lines, or model.ErrNotFound.
func (r *Order) Order(ctx context.Context, id string) (*model.Order, error) {
	return load(ctx, r.q, id, false)
}

// Settle runs decide under the order's row lock and applies the Move it returns: the new status,
// its history row and the event of that status, in one transaction. decide may call
// other services (the lock keeps the consumer, the expiry job and the saga from acting on the same order
// at once); an error from it changes nothing. model.ErrNotFound when there is no such order.
func (r *Order) Settle(ctx context.Context, id, actor string, decide func(model.Order) (model.Move, error)) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		o, err := load(ctx, r.q.WithTx(tx), id, true)
		if err != nil {
			return err
		}
		m, err := decide(*o)
		if err != nil || m.To == "" {
			return err
		}
		if !model.CanMove(o.Status, m.To) {
			return fmt.Errorf("order %s: %s to %s is not allowed", id, o.Status, m.To)
		}
		return r.settle(ctx, tx, o, m, actor, time.Now())
	})
}

// settle applies a Move to the locked order o in tx; at is when it was delivered, if that is the move.
func (r *Order) settle(ctx context.Context, tx pgx.Tx, o *model.Order, m model.Move, actor string, at time.Time) error {
	q := r.q.WithTx(tx)
	id := o.ID
	var reason *string
	if m.Reason != "" {
		reason = &m.Reason
	}
	eventID := newID()
	if err := q.SetOrderStatus(ctx, sqlcdb.SetOrderStatusParams{ID: id, Status: m.To, At: at, Reason: reason}); err != nil {
		return fmt.Errorf("set order status: %w", err)
	}
	if err := q.InsertTransition(ctx, sqlcdb.InsertTransitionParams{ID: eventID, OrderID: id, FromStatus: &o.Status, ToStatus: m.To, Actor: actor, Reason: reason}); err != nil {
		return fmt.Errorf("insert transition: %w", err)
	}
	if m.Audit != "" {
		admin, err := uuid.Parse(m.Staff)
		if err != nil {
			return fmt.Errorf("staff id: %w", err)
		}
		if err := audit.Append(ctx, tx, audit.Entry{Actor: admin, Action: m.Audit, EntityType: "order", EntityID: id,
			Before: jsonOf(map[string]any{"status": o.Status}), After: jsonOf(map[string]any{"status": m.To})}); err != nil {
			return err
		}
	}
	switch m.To {
	case model.Confirmed:
		return outbox.Append(ctx, tx, "order", id, "order.confirmed", &eventsv1.OrderConfirmed{EventId: eventID, OccurredAt: timestamppb.Now(), OrderId: id, UserId: o.UserID, Lines: eventLines(o)})
	case model.Cancelled:
		if err := reverseFlash(ctx, q, o); err != nil {
			return err
		}
		if err := reverseVoucher(ctx, q, id); err != nil {
			return err
		}
		if err := giveBackPoints(ctx, q, id); err != nil {
			return err
		}
		return outbox.Append(ctx, tx, "order", id, "order.cancelled", &eventsv1.OrderCancelled{EventId: eventID, OccurredAt: timestamppb.Now(), OrderId: id, Reason: m.Reason, UserId: o.UserID})
	case model.Returned:
		// only an undelivered order can reach RETURNED until returns exist (model.moves)
		return outbox.Append(ctx, tx, "order", id, "order.returned", &eventsv1.OrderReturned{EventId: eventID, OccurredAt: timestamppb.Now(), OrderId: id, ReturnType: model.ReturnDeliveryFailed, UserId: o.UserID})
	case model.Delivered:
		if err := r.EarnPoints(ctx, tx, id); err != nil {
			return err
		}
		return outbox.Append(ctx, tx, "order", id, "order.delivered", &eventsv1.OrderDelivered{EventId: eventID, OccurredAt: timestamppb.Now(), OrderId: id, UserId: o.UserID})
	case model.Shipped, model.DeliveryFailed, model.Returning: // nobody listens to these yet
		return nil
	}
	return fmt.Errorf("order %s: no event for %s", id, m.To)
}

// eventLines are the lines of o as order.confirmed tells them: ids and money, as read back from the order.
func eventLines(o *model.Order) []*eventsv1.OrderLine {
	lines := make([]*eventsv1.OrderLine, len(o.Lines))
	for i, l := range o.Lines {
		lines[i] = &eventsv1.OrderLine{ProductId: l.ProductID, SkuId: l.SkuID, Quantity: l.Qty, UnitPriceVnd: l.Price, LineTotalVnd: l.Total, IsGift: l.Gift, IsFlashSale: l.FlashSaleID != ""}
	}
	return lines
}

// Expired returns up to 100 orders still PENDING_PAYMENT that were placed longer ago than d, oldest
// first. It takes no lock: Settle rechecks each one.
func (r *Order) Expired(ctx context.Context, d time.Duration) ([]string, error) {
	ids, err := r.q.ExpiredOrders(ctx, d.Seconds())
	return ids, wrap("expired orders", err)
}

// load reads an order and its lines, locking the order row when lock is set.
func load(ctx context.Context, q *sqlcdb.Queries, id string, lock bool) (*model.Order, error) {
	get := q.GetOrder
	if lock {
		get = func(ctx context.Context, id string) (sqlcdb.GetOrderRow, error) {
			row, err := q.LockOrder(ctx, id)
			return sqlcdb.GetOrderRow(row), err
		}
	}
	row, err := get(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get order: %w", err)
	}
	items, err := q.GetOrderItems(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get order items: %w", err)
	}
	o := &model.Order{ID: id, Number: row.OrderNumber, Status: row.Status, Method: row.PaymentMethod, Subtotal: row.Subtotal, Voucher: row.VoucherDiscount, Points: row.PointsDiscount, Total: row.Total, PlacedAt: row.PlacedAt.UTC(), Lines: make([]model.OrderLine, len(items))}
	if row.UserID != nil { // NULL once the account is deleted
		o.UserID = *row.UserID
	}
	for i, it := range items {
		o.Lines[i] = model.OrderLine{SkuID: it.SkuID, ProductID: it.ProductID, Name: it.ProductName, Variant: it.VariantLabel, Code: it.SkuCode, Price: it.UnitPrice, Qty: it.Qty, Restricted: it.PromotionRestricted, Gift: it.IsGift, Voucher: it.LineVoucherDiscount, Points: it.LinePointsDiscount, Total: it.LineTotal}
		if it.FlashSaleID != nil {
			o.Lines[i].FlashSaleID = *it.FlashSaleID
		}
	}
	if lock { // a statement of its own: see LiveShipmentOfOrder
		_, err := q.LiveShipmentOfOrder(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("live shipment: %w", err)
		}
		o.Shipping = err == nil
	}
	return o, nil
}

// Place writes the order, its lines, its first status and the order.created event in one transaction (taking the
// flash-sale quota and the voucher's use with them), and sets p.Order.Number. The key is locked first: when another request has
// taken it over since, nothing is written and the error is model.ErrFenced.
func (r *Order) Place(ctx context.Context, p model.Placement) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockKey(ctx, sqlcdb.LockKeyParams{UserID: p.UserID, Key: p.Key, LockVersion: p.Version}); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrFenced
		} else if err != nil {
			return fmt.Errorf("lock key: %w", err)
		}
		// After the key, so ErrBusy never comes from a rival holder of the key (its answer is ErrFenced): a hot flash-sale
		// or voucher row must not hold the request until the saga's deadline.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '2s'"); err != nil {
			return fmt.Errorf("set lock timeout: %w", err)
		}
		o := p.Order
		inserted := false
		for i := 0; i < 3 && !inserted; i++ { // a taken number is a 1-in-10^12 event: three draws are plenty
			o.Number = newNumber()
			n, err := q.InsertOrder(ctx, sqlcdb.InsertOrderParams{
				ID: o.ID, OrderNumber: o.Number, UserID: p.UserID, PaymentMethod: o.Method, Subtotal: o.Subtotal, VoucherDiscount: o.Voucher, PointsDiscount: o.Points, Total: o.Total,
				ShipRecipientName: p.Address.Recipient, ShipPhoneE164: p.Address.Phone, ShipProvinceCode: p.Address.ProvinceCode,
				ShipWardCode: p.Address.WardCode, ShipStreetLine: p.Address.Street, ShipAddressText: p.Address.Text,
				CustomerNote: p.Note, Locale: p.Locale,
			})
			if err != nil {
				return fmt.Errorf("insert order: %w", err)
			}
			inserted = n == 1
		}
		if !inserted {
			return errors.New("no free order number")
		}
		var shares, points int64
		for i, l := range o.Lines {
			if err := q.InsertOrderItem(ctx, sqlcdb.InsertOrderItemParams{
				OrderID: o.ID, LineNo: int16(i + 1), SkuID: l.SkuID, ProductID: l.ProductID, ProductName: l.Name, // #nosec G115 -- at most 100 lines
				VariantLabel: l.Variant, SkuCode: l.Code, UnitPrice: l.Price, Qty: l.Qty, LineVoucherDiscount: l.Voucher, LinePointsDiscount: l.Points, IsGift: l.Gift, PromotionRestricted: l.Restricted, FlashSaleID: l.FlashSaleID,
			}); err != nil {
				return fmt.Errorf("insert order item: %w", err)
			}
			shares += l.Voucher
			points += l.Points
		}
		if shares != o.Voucher || points != o.Points { // Σ lines = the order's column: no constraint can say it
			return fmt.Errorf("order %s: line vouchers add up to %d, not %d, or line points to %d, not %d", o.ID, shares, o.Voucher, points, o.Points)
		}
		if err := q.InsertStatusHistory(ctx, sqlcdb.InsertStatusHistoryParams{ID: newID(), OrderID: o.ID}); err != nil {
			return fmt.Errorf("insert status history: %w", err)
		}
		if err := takeFlash(ctx, tx, q, p.UserID, o.Lines); err != nil {
			return err
		}
		if p.VoucherID != "" {
			if err := useVoucher(ctx, q, p); err != nil {
				return err
			}
		}
		if o.Points > 0 {
			if err := spendPoints(ctx, q, p.UserID, o.ID, o.Points/loyalty.Value); err != nil {
				return err
			}
		}
		return outbox.Append(ctx, tx, "order", o.ID, "order.created", &eventsv1.OrderCreated{
			EventId: newID(), OccurredAt: timestamppb.Now(), OrderId: o.ID, OrderNumber: o.Number, TotalVnd: o.Total, PaymentMethod: o.Method,
		})
	})
	if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && (pe.Code == "55P03" || pe.Code == "40P01" || pe.Code == "40001") { // lock not available, deadlock, serialization failure: rolled back, nothing written, safe to send again
		return fmt.Errorf("%w: %w", model.ErrBusy, err)
	} else if errors.As(err, &pe) && (strings.HasPrefix(pe.Code, "22") || strings.HasPrefix(pe.Code, "23")) { // data exception, integrity violation
		return fmt.Errorf("%w: %w", model.ErrRejected, err)
	}
	return err
}

// useVoucher takes a use of the voucher, in the lock order orders (just written) -> vouchers -> voucher_user_usage. The
// shopper's checks ran before the stock was held; what only this transaction can see is a use that a parallel
// checkout took meanwhile.
func useVoucher(ctx context.Context, q *sqlcdb.Queries, p model.Placement) error {
	limit, err := q.UseVoucher(ctx, sqlcdb.UseVoucherParams{ID: p.VoucherID, UserID: p.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.RefusedError{Refusal: model.RefusalVoucherLimitReached}
	} else if err != nil {
		return fmt.Errorf("use voucher: %w", err)
	}
	if n, err := q.UseVoucherByUser(ctx, sqlcdb.UseVoucherByUserParams{VoucherID: p.VoucherID, UserID: p.UserID, PerUserLimit: limit}); err != nil {
		return fmt.Errorf("use voucher by user: %w", err)
	} else if n == 0 {
		return model.RefusedError{Refusal: model.RefusalVoucherLimitReached}
	}
	return wrap("insert redemption", q.InsertRedemption(ctx, sqlcdb.InsertRedemptionParams{VoucherID: p.VoucherID, OrderID: p.Order.ID, UserID: &p.UserID, DiscountAmount: p.Order.Voucher}))
}

// reverseVoucher gives back the use an order took, once: the redemption flips from APPLIED, so a second cancellation
// finds nothing. The shopper's own count is left alone when their account is gone (user_id NULL).
func reverseVoucher(ctx context.Context, q *sqlcdb.Queries, orderID string) error {
	r, err := q.ReverseRedemption(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("reverse redemption: %w", err)
	}
	if err := q.ReleaseVoucher(ctx, r.VoucherID); err != nil {
		return fmt.Errorf("release voucher: %w", err)
	}
	if r.UserID == nil {
		return nil
	}
	return wrap("release voucher use", q.ReleaseVoucherByUser(ctx, sqlcdb.ReleaseVoucherByUserParams{VoucherID: r.VoucherID, UserID: *r.UserID}))
}

// Voucher returns the voucher with this code as the shopper sees it, or model.ErrNotFound.
func (r *Order) Voucher(ctx context.Context, userID, code string) (model.Voucher, error) {
	v, err := r.q.GetVoucher(ctx, sqlcdb.GetVoucherParams{UserID: userID, Code: code})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Voucher{}, model.ErrNotFound
	}
	return model.Voucher{ID: v.ID, Kind: v.Kind, Value: v.Value, MaxDiscount: v.MaxDiscount, MinOrder: v.MinOrderTotal, StartsAt: v.StartsAt, EndsAt: v.EndsAt,
		UsageLimit: v.UsageLimit, UsedCount: v.UsedCount, PerUserLimit: v.PerUserLimit, UserUsed: v.UserUsed, Public: v.IsPublic, Assigned: v.Assigned}, wrap("get voucher", err)
}

// GiftRules returns the gift rules in force now.
func (r *Order) GiftRules(ctx context.Context) ([]model.GiftRule, error) {
	rows, err := r.q.ActiveGiftRules(ctx)
	out := make([]model.GiftRule, len(rows))
	for i, g := range rows {
		out[i] = model.GiftRule{TriggerSku: g.TriggerSkuID, GiftSku: g.GiftSkuID, MinOrder: g.MinOrderTotal, Qty: g.GiftQty}
	}
	return out, wrap("gift rules", err)
}

// crockford is the base32 alphabet without I, L, O and U: an order number is read out over the phone.
var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// newNumber returns "NB-" and 40 random bits as eight characters.
func newNumber() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b) // never fails (Go 1.24)
	return "NB-" + crockford.EncodeToString(b)
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func wrap(what string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
