// Package service holds order's use cases: the checkout saga (docs/backend-plan.html §5.1) made safe to send
// twice by the Idempotency-Key (§5.3), and what settles an order afterwards: the payment's events and the
// expiry job (§5.9).
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/loyalty"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/promotion"
)

// Store is the order database (repository.Order). Complete, Unlock, Drop and Place act only for the
// request that holds the key at the given version.
type Store interface {
	Claim(ctx context.Context, userID, key string, hash []byte, orderID string) (model.Claim, error)
	Place(ctx context.Context, p model.Placement) error
	Complete(ctx context.Context, userID, key string, version int32, res model.Result) error
	Unlock(ctx context.Context, userID, key string, version int32) error
	Drop(ctx context.Context, userID, key string, version int32) error
	DeleteOldKeys(ctx context.Context) (int64, error)
	// Order is model.ErrNotFound for an id that is no order.
	Order(ctx context.Context, id string) (*model.Order, error)
	// CreateShipment and RecordShipmentEvent are the staff's shipping writes (shipment.go).
	CreateShipment(ctx context.Context, staff uuid.UUID, orderID string, s model.Shipment) (model.Shipment, error)
	RecordShipmentEvent(ctx context.Context, staff uuid.UUID, ev model.ShipmentEvent) (model.ShipmentResult, error)
	// StaffOrders and StaffOrder are the staff's reads (staff_order.go).
	StaffOrders(ctx context.Context, status, token string) ([]model.StaffOrder, string, error)
	StaffOrder(ctx context.Context, id string) (*model.StaffOrder, error)
	AuditReveal(ctx context.Context, staff uuid.UUID, id string) error
	// MyOrder is model.ErrNotFound for an order that is not the user's; MyOrders' next is "" at the last page (my_order.go).
	MyOrder(ctx context.Context, userID, id string) (*model.Order, error)
	MyOrders(ctx context.Context, userID string, size int32, token string) ([]model.Order, string, error)
	// Purchased is model.ErrNotFound unless the user bought the product in the delivered order lately.
	Purchased(ctx context.Context, userID, orderID, productID string) error
	Notice(ctx context.Context, orderID string) (model.OrderNotice, error)
	// CODOrders and DeliveredCOD serve the COD statements (cod.go); DeliveredCOD is id and number, at most 1001.
	CODOrders(ctx context.Context, carrier string, tracking []string) ([]model.CODRow, error)
	DeliveredCOD(ctx context.Context) (ids, numbers []string, err error)
	// Settle runs decide under the order's row lock and applies the Move it returns (status, history, event).
	Settle(ctx context.Context, id, actor string, decide func(model.Order) (model.Move, error)) error
	Expired(ctx context.Context, d time.Duration) ([]string, error)
	// Voucher is model.ErrNotFound for a code that does not exist.
	Voucher(ctx context.Context, userID, code string) (model.Voucher, error)
	GiftRules(ctx context.Context) ([]model.GiftRule, error)
	// FlashTerms is what the flash sales running now offer this shopper, read without a lock; a key not in the map is no sale.
	FlashTerms(ctx context.Context, userID string, keys []model.FlashKey) (map[model.FlashKey]model.FlashTerms, error)
	// ExpirePoints sends the points lots past their date to 0; PointsDrift lists accounts whose balance disagrees with their lots or ledger.
	ExpirePoints(ctx context.Context) error
	// SpendablePoints is read without a lock: a filter before the stock is held, not the decision.
	SpendablePoints(ctx context.Context, userID string) (int64, error)
	PointsDrift(ctx context.Context) ([]string, error)
}

// Catalog is what order asks of catalog. Quote leaves out a SKU that cannot be sold now (unknown
// or inactive). Reserve is model.ErrOutOfStock
// when a line lacks stock; Reserve, Commit and Release are idempotent per order id, and never run for
// one order at the same time (the order's row lock in Store.Settle). Commit is model.ErrHoldExpired when
// the hold is gone and model.ErrOutOfStock when only expired lots remain.
type Catalog interface {
	Quote(ctx context.Context, skuIDs []string, locale string) (map[string]model.Quote, error)
	Reserve(ctx context.Context, orderID string, lines []model.Line) error
	Commit(ctx context.Context, orderID string) error
	Release(ctx context.Context, orderID string) error
}

// Addresses reads a shipping address of the shopper whose access token is given (user). It is
// model.ErrNotFound for an address that is not theirs, or of an account that is not active.
type Addresses interface {
	Address(ctx context.Context, token, id string) (model.Address, error)
}

// Payments is what order asks of payment. Of is model.ErrNotFound for an order with no payment; Create
// is idempotent per order; Refund gives back the whole payment, once.
type Payments interface {
	Create(ctx context.Context, orderID, method string, amount int64, expires time.Time, buyer model.Buyer) (model.Payment, error)
	Of(ctx context.Context, orderID string) (model.Payment, error)
	Refund(ctx context.Context, paymentID, reason string) error
	// RecordCOD is payment's COD statement: model.ErrStatementConflict for another statement under the same reference.
	RecordCOD(ctx context.Context, staff string, st model.CODStatement, lines []model.CODLine) (model.CODRecorded, error)
}

// Order places orders and settles them.
type Order struct {
	store     Store
	catalog   Catalog
	addresses Addresses
	payments  Payments
	log       *slog.Logger
	tun       func() model.Tunables // the config service's, or the defaults: required
}

// New returns the use cases over the ports.
func New(store Store, catalog Catalog, addresses Addresses, payments Payments, log *slog.Logger, tun func() model.Tunables) *Order {
	return &Order{store: store, catalog: catalog, addresses: addresses, payments: payments, log: log, tun: tun}
}

// The three clocks of an order (docs/backend-plan.html §5.1): the shopper has model.PaymentWindow to pay at the
// provider; an order still unpaid Tunables.ExpireAfter after it was placed is cancelled (the margin is for a
// callback in flight); and catalog holds the stock for 20 minutes, so a payment that arrives later still
// finds it, or buys it again.
const (
	// sagaTimeout is under the key's 30-second hold, so a request that is still working holds the key.
	sagaTimeout    = 20 * time.Second
	cleanupTimeout = 5 * time.Second // the writes that undo a failed attempt must not wait on the caller
	cleanupEvery   = time.Hour
	loyaltyEvery   = 24 * time.Hour
	expireEvery    = time.Minute
	actorSaga      = "system:saga"
	actorPayment   = "system:payment"
	actorExpiry    = "system:expiry"
)

var voucherCode = regexp.MustCompile(`^[A-Z0-9-]{4,32}$`)

var methods = []string{"COD", "VNPAY", "MOMO", "ZALOPAY"}

// Create places the order of the shopper userID (token is the access token they sent, for user),
// once per key: asked again it answers the same without placing another; a failure that says
// nothing about the request (a service down, a timeout) leaves the key free to be tried again at
// once, with the same order id so that stock is never held twice. A refusal comes back in the
// Result and frees the key too, after releasing any stock an earlier attempt held. The saga does
// not stop when the caller gives up: it would leave stock held with no order.
//
// Once the order is written nothing is undone any more: a failure of step 4 only frees the key, and the
// next try finds the order and goes on from there.
func (o *Order) Create(ctx context.Context, userID, token string, in model.Request) (model.Result, error) {
	hash, err := validate(in)
	if err != nil {
		return model.Result{}, err
	}
	c, err := o.store.Claim(ctx, userID, in.Key, hash, uuid.Must(uuid.NewV7()).String())
	if err != nil {
		return model.Result{}, err
	}
	switch c.State {
	case model.Completed:
		return c.Result, nil
	case model.InProgress:
		return model.Result{Refusal: model.RefusalInProgress}, nil
	case model.Reused:
		return model.Result{Refusal: model.RefusalKeyReused}, nil
	}
	run, cancel := context.WithTimeout(context.WithoutCancel(ctx), sagaTimeout)
	defer cancel()
	ord, res, reserved, err := o.place(run, userID, token, c, in)
	clean, cancelClean := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancelClean()
	refused := err == nil && ord == nil
	if refused || errors.Is(err, model.ErrRejected) || errors.Is(err, model.ErrBusy) { // nothing can come of this key (or the placement was rolled back): free it, after undoing what may be held
		ferr := o.free(clean, userID, in.Key, c, reserved)
		if ferr == nil && refused {
			return res, nil
		}
		if ferr == nil {
			return model.Result{}, err
		}
		err = ferr
	}
	if err == nil {
		res, err = o.finish(run, userID, in, c, ord)
	}
	if errors.Is(err, model.ErrFenced) { // another request took the key over: its answer is the answer
		return model.Result{Refusal: model.RefusalInProgress}, nil
	}
	if err != nil {
		if uerr := o.store.Unlock(clean, userID, in.Key, c.Version); uerr != nil {
			o.log.ErrorContext(ctx, "could not free an idempotency key", "error", uerr)
		}
		return model.Result{}, err
	}
	return res, nil
}

// free releases the stock an earlier attempt may have held (always after a takeover: the attempt that
// died may have held it), then deletes the key so the shopper can send the request again. A key
// that cannot be deleted is not an error: it runs out, and the next holder releases again.
func (o *Order) free(ctx context.Context, userID, key string, c model.Claim, reserved bool) error {
	if _, err := o.store.Order(ctx, c.OrderID); err == nil { // an order exists: its stock is not ours to release
		return nil
	}
	if reserved || c.Version > 0 {
		if err := o.catalog.Release(ctx, c.OrderID); err != nil {
			return err
		}
	}
	if err := o.store.Drop(ctx, userID, key, c.Version); err != nil {
		o.log.WarnContext(ctx, "could not delete an idempotency key", "error", err)
	}
	return nil
}

// place is steps 0-3: it returns the order as written, or no order and the refusal. An order already
// written under this key (a takeover after step 3) is returned as it is: nothing is held or written twice.
// reserved says stock may be held for the order.
func (o *Order) place(ctx context.Context, userID, token string, c model.Claim, in model.Request) (ord *model.Order, res model.Result, reserved bool, err error) {
	if ord, err = o.store.Order(ctx, c.OrderID); err == nil || !errors.Is(err, model.ErrNotFound) {
		return ord, res, false, err
	}
	if res, reserved, err = o.saga(ctx, userID, token, c, in); err != nil || res.Order == nil {
		return nil, res, reserved, err
	}
	ord, err = o.store.Order(ctx, c.OrderID) // as written: its number and time
	return ord, res, reserved, err
}

// saga runs the steps up to the order being written. reserved says stock may be held for the order.
func (o *Order) saga(ctx context.Context, userID, token string, c model.Claim, in model.Request) (res model.Result, reserved bool, err error) {
	addr, err := o.addresses.Address(ctx, token, in.AddressID)
	if errors.Is(err, model.ErrNotFound) {
		return model.Result{Refusal: model.RefusalAddressNotFound}, false, nil
	}
	if err != nil {
		return res, false, err
	}
	var voucher model.Voucher
	if in.VoucherCode != "" {
		if voucher, err = o.store.Voucher(ctx, userID, in.VoucherCode); errors.Is(err, model.ErrNotFound) {
			return model.Result{Refusal: model.RefusalVoucherNotFound}, false, nil
		} else if err != nil {
			return res, false, err
		}
	}
	rules, err := o.store.GiftRules(ctx)
	if err != nil {
		return res, false, err
	}
	ids := make([]string, len(in.Lines))
	for i, l := range in.Lines {
		ids[i] = l.SkuID
	}
	quotes, err := o.catalog.Quote(ctx, ids, in.Locale)
	if err != nil {
		return res, false, err
	}
	var flash []model.FlashKey
	for id, q := range quotes {
		if q.FlashSaleID != "" {
			flash = append(flash, model.FlashKey{SaleID: q.FlashSaleID, SkuID: id})
		}
	}
	terms := map[model.FlashKey]model.FlashTerms{}
	if len(flash) > 0 {
		if terms, err = o.store.FlashTerms(ctx, userID, flash); err != nil {
			return res, false, err
		}
	}
	order := &model.Order{ID: c.OrderID, Status: model.Pending, Method: in.Method, Lines: make([]model.OrderLine, len(in.Lines))}
	for i, l := range in.Lines {
		q, ok := quotes[l.SkuID]
		if !ok {
			return model.Result{Refusal: model.RefusalSkuUnavailable, SkuID: l.SkuID}, false, nil
		}
		t, known := terms[model.FlashKey{SaleID: q.FlashSaleID, SkuID: l.SkuID}]
		price, sale, ref, current := priced(q, t, known, l)
		if ref != model.RefusalNone {
			return model.Result{Refusal: ref, SkuID: l.SkuID, Price: current}, false, nil
		}
		order.Lines[i] = model.OrderLine{SkuID: l.SkuID, ProductID: q.ProductID, Name: q.Name, Variant: q.Variant, Code: q.Code, Price: price, Qty: l.Qty, Restricted: q.Restricted, FlashSaleID: sale}
		order.Subtotal += price * int64(l.Qty)
	}
	if in.VoucherCode != "" {
		shares, off, ref := promotion.Discount(voucher, order.Lines, time.Now())
		if ref != model.RefusalNone {
			return model.Result{Refusal: ref}, false, nil
		}
		for i, share := range shares {
			order.Lines[i].Voucher = share
		}
		order.Voucher = off
	}
	if in.Points > 0 {
		off := in.Points * loyalty.Value
		caps := loyalty.Caps(order.Lines)
		var room int64
		for _, c := range caps {
			room += c
		}
		if off > room {
			return model.Result{Refusal: model.RefusalPointsNotApplicable}, false, nil
		}
		for i, share := range promotion.Allocate(off, caps) {
			order.Lines[i].Points = share
		}
		order.Points = off
		have, err := o.store.SpendablePoints(ctx, userID)
		if err != nil {
			return res, false, err
		}
		if have < in.Points { // before the stock is held: a shopper with none cannot make others see it gone
			return model.Result{Refusal: model.RefusalPointsInsufficient}, false, nil
		}
	}
	order.Total = order.Subtotal - order.Voucher - order.Points // shipping arrives with its step
	if order.Total == 0 {
		order.Method = "ZERO_TOTAL"
	}
	gifts := promotion.Gifts(rules, order.Lines)
	giftQuotes := map[string]model.Quote{}
	if len(gifts) > 0 { // a call of their own: the lines may already fill the 100 SKUs one Quote takes
		giftIDs := make([]string, len(gifts))
		for i, g := range gifts {
			giftIDs[i] = g.SkuID
		}
		if giftQuotes, err = o.catalog.Quote(ctx, giftIDs, in.Locale); err != nil {
			return res, false, err
		}
	}
	held := slices.Clone(in.Lines)
	for _, g := range gifts {
		if q, ok := giftQuotes[g.SkuID]; ok && !q.Restricted {
			held = append(held, g)
			order.Lines = append(order.Lines, model.OrderLine{SkuID: g.SkuID, ProductID: q.ProductID, Name: q.Name, Variant: q.Variant, Code: q.Code, Qty: g.Qty, Gift: true})
		}
	}
	err = o.catalog.Reserve(ctx, c.OrderID, held)
	if errors.Is(err, model.ErrOutOfStock) && len(held) > len(in.Lines) { // all or nothing, so nothing is held: the gifts are a bonus, not a reason to refuse
		order.Lines, held = order.Lines[:len(in.Lines)], in.Lines
		err = o.catalog.Reserve(ctx, c.OrderID, held)
	}
	if errors.Is(err, model.ErrOutOfStock) {
		return model.Result{Refusal: model.RefusalOutOfStock}, false, nil
	} else if err != nil {
		return res, true, err // unknown whether it was held
	}
	err = o.store.Place(ctx, model.Placement{UserID: userID, Key: in.Key, Version: c.Version, Order: order, Address: addr, Note: in.Note, Locale: in.Locale, VoucherID: voucher.ID})
	if re := (model.RefusedError{}); errors.As(err, &re) { // a parallel checkout took the last use or quota: the stock is released with the key
		return model.Result{Refusal: re.Refusal, SkuID: re.SkuID, Price: quotes[re.SkuID].Regular}, true, nil
	}
	return model.Result{Order: order}, true, err
}

// finish is step 4: the payment. COD, and an order that has nothing to pay (ZERO_TOTAL, no payment is opened), is
// confirmed at once (the stock is sold; the COD shopper pays on delivery);
// an online order waits for payment.succeeded. An order that has left PENDING_PAYMENT, or whose payment
// window has closed (the expiry job cancels it), is answered as it is. Then the key keeps the answer.
// Time: the saga's 20 seconds are shared by steps 0-4; a step 4 that runs out frees the key and the next
// try resumes here.
func (o *Order) finish(ctx context.Context, userID string, in model.Request, c model.Claim, ord *model.Order) (model.Result, error) {
	res := model.Result{Order: ord}
	if ord.Status == model.Pending && time.Since(ord.PlacedAt) < model.PaymentWindow {
		var err error
		if ord.Method != "ZERO_TOTAL" { // nothing to pay
			var p model.Payment
			p, err = o.payments.Create(ctx, ord.ID, ord.Method, ord.Total, ord.PlacedAt.Add(model.PaymentWindow), model.Buyer{IP: in.ClientIP, Locale: in.Locale})
			if err != nil {
				return res, err
			}
			res.RedirectURL = p.RedirectURL
		}
		if ord.Method == "COD" || ord.Method == "ZERO_TOTAL" {
			if err := o.store.Settle(ctx, ord.ID, actorSaga, o.confirmable(ctx)); err != nil {
				return res, err
			}
			if res.Order, err = o.store.Order(ctx, ord.ID); err != nil {
				return res, err
			}
		}
	}
	return res, o.store.Complete(ctx, userID, in.Key, c.Version, res)
}

// confirmable is the decision that sells a PENDING_PAYMENT order's stock and confirms it, or cancels it when
// the stock is gone, and leaves an order that is no longer waiting alone.
func (o *Order) confirmable(ctx context.Context) func(model.Order) (model.Move, error) {
	return func(ord model.Order) (model.Move, error) {
		if ord.Status != model.Pending {
			return model.Move{}, nil
		}
		return o.sell(ctx, ord)
	}
}

// sell commits the order's stock and moves it to CONFIRMED. A hold that is gone (released, or past its 20
// minutes) is taken again first; when the stock is not there any more the order is CANCELLED instead.
func (o *Order) sell(ctx context.Context, ord model.Order) (model.Move, error) {
	err := o.catalog.Commit(ctx, ord.ID)
	if errors.Is(err, model.ErrHoldExpired) {
		lines := make([]model.Line, len(ord.Lines))
		for i, l := range ord.Lines {
			lines[i] = model.Line{SkuID: l.SkuID, Qty: l.Qty, ExpectedPrice: l.Price}
		}
		if err = o.catalog.Reserve(ctx, ord.ID, lines); err == nil {
			err = o.catalog.Commit(ctx, ord.ID)
		}
	}
	switch {
	case err == nil:
		return model.Move{To: model.Confirmed}, nil
	case errors.Is(err, model.ErrOutOfStock), errors.Is(err, model.ErrHoldExpired): // what Reserve may have just held goes back
		return model.Move{To: model.Cancelled, Reason: model.ReasonOutOfStock}, o.catalog.Release(ctx, ord.ID)
	}
	return model.Move{}, err
}

// PaymentSucceeded is what payment.succeeded does: the order is confirmed, its stock sold. Money that
// cannot be kept is refunded: the order was cancelled meanwhile (the expiry job ran before the callback), the
// stock is gone, or the amount is not the order's (that order is cancelled too). A repeat does nothing. The error is model.ErrNotFound for
// an order that does not exist: a payment for it is a bug, and the event goes to failed_events.
func (o *Order) PaymentSucceeded(ctx context.Context, paymentID, orderID string, amount int64) error {
	var refund string
	err := o.store.Settle(ctx, orderID, actorPayment, func(ord model.Order) (model.Move, error) {
		switch {
		case ord.Total != amount:
			o.log.ErrorContext(ctx, "payment does not match its order: refunding", "payment_id", paymentID, "order_id", orderID, "paid", amount, "total", ord.Total)
			refund = "ORPHAN_PAYMENT"
			return o.cancellable(ctx, model.ReasonPaymentFailed)(ord) // its one paid payment is this one: nothing else can settle the order
		case ord.Status == model.Cancelled:
			refund = "ORDER_CANCELLED"
		case ord.Status == model.Pending:
			m, err := o.sell(ctx, ord)
			if m.To == model.Cancelled {
				refund = "OUT_OF_STOCK_AFTER_PAYMENT"
			}
			return m, err
		}
		return model.Move{}, nil
	})
	if err == nil && refund != "" {
		err = o.payments.Refund(ctx, paymentID, refund)
	}
	return err
}

// Cancel is a staff cancel of a CONFIRMED order (a cancelled one is left as it is). Its stock goes back and a paid payment
// is refunded by the order.cancelled event it writes (catalog and payment each follow it).
func (o *Order) Cancel(ctx context.Context, staff uuid.UUID, id string) (string, error) {
	if !canonical(id) {
		return "", invalid("id")
	}
	err := o.store.Settle(ctx, id, "admin:"+staff.String(), func(ord model.Order) (model.Move, error) {
		switch ord.Status {
		case model.Confirmed:
			if ord.Shipping { // the carrier may hold the goods: cancel the shipment first
				return model.Move{}, model.ErrHasShipment
			}
			return model.Move{To: model.Cancelled, Reason: model.ReasonStaff, Audit: "order.cancel", Staff: staff.String()}, nil
		case model.Cancelled:
			return model.Move{}, nil
		}
		return model.Move{}, model.ErrNotCancellable
	})
	return model.Cancelled, err
}

// PaymentFailed is what payment.failed does: a PENDING_PAYMENT order is cancelled and its stock released.
func (o *Order) PaymentFailed(ctx context.Context, orderID string) error {
	return o.store.Settle(ctx, orderID, actorPayment, o.cancellable(ctx, model.ReasonPaymentFailed))
}

// cancellable is the decision that cancels a PENDING_PAYMENT order and releases its stock.
func (o *Order) cancellable(ctx context.Context, reason string) func(model.Order) (model.Move, error) {
	return func(ord model.Order) (model.Move, error) {
		if ord.Status != model.Pending {
			return model.Move{}, nil
		}
		return model.Move{To: model.Cancelled, Reason: reason}, o.catalog.Release(ctx, ord.ID)
	}
}

// Expire settles, once, every order that is still PENDING_PAYMENT 15 minutes after it was placed (every
// method: a COD order still waiting means its saga never finished). One whose payment has succeeded is
// settled as payment.succeeded would (the event may be parked after an outage: this pass is what heals it);
// any other is cancelled and its stock released. A failure on one order does not stop the others.
func (o *Order) Expire(ctx context.Context) error {
	ids, err := o.store.Expired(ctx, o.tun().ExpireAfter())
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		var err error
		if p, perr := o.payments.Of(ctx, id); perr == nil && p.Status == "SUCCEEDED" {
			err = o.PaymentSucceeded(ctx, p.ID, id, p.Amount)
		} else {
			err = o.store.Settle(ctx, id, actorExpiry, o.unpaid(ctx, id))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("expire order %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// unpaid is the decision of the expiry job, taken under the order's lock: what was settled since is left alone.
func (o *Order) unpaid(ctx context.Context, id string) func(model.Order) (model.Move, error) {
	cancel := o.cancellable(ctx, model.ReasonPaymentExpired)
	return func(ord model.Order) (model.Move, error) {
		if ord.Status != model.Pending || time.Since(ord.PlacedAt) < o.tun().ExpireAfter() {
			return model.Move{}, nil
		}
		p, err := o.payments.Of(ctx, id)
		if err == nil && p.Status == "SUCCEEDED" { // paid since Expire asked: the next pass settles it
			return model.Move{}, nil
		}
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return model.Move{}, err
		}
		return cancel(ord)
	}
}

// validate checks the request at the boundary and returns its hash: the same request in any line
// order hashes the same, so a retry that reorders is still the same request.
func validate(in model.Request) ([]byte, error) {
	bad := func(what string) ([]byte, error) { return nil, fmt.Errorf("%w: %s", model.ErrInvalidArgument, what) }
	if n := len(in.Key); n < 16 || n > 64 {
		return bad("idempotency key must be 16-64 characters")
	}
	if n := len(in.Lines); n < 1 || n > model.MaxLines {
		return bad("1-100 lines")
	}
	if !canonical(in.AddressID) || !slices.Contains(methods, in.Method) || in.Locale != "vi" && in.Locale != "en" || utf8.RuneCountInString(in.Note) > model.MaxNote {
		return bad("address id, payment method, locale or note")
	}
	if in.VoucherCode != "" && !voucherCode.MatchString(in.VoucherCode) {
		return bad("voucher code")
	}
	if in.Points < 0 || in.Points > model.MaxPoints {
		return bad("points")
	}
	lines := slices.Clone(in.Lines)
	slices.SortFunc(lines, func(a, b model.Line) int { return strings.Compare(a.SkuID, b.SkuID) })
	for i, l := range lines {
		if !canonical(l.SkuID) || l.Qty < 1 || l.Qty > model.MaxQty || l.ExpectedPrice < 1 || i > 0 && l.SkuID == lines[i-1].SkuID {
			return bad("a line has a bad SKU id, quantity or price, or a SKU is twice")
		}
	}
	b, err := json.Marshal(struct {
		Lines                                  []model.Line
		Address, Method, Note, Locale, Voucher string
		Points                                 int64
	}{lines, in.AddressID, in.Method, in.Note, in.Locale, in.VoucherCode, in.Points})
	h := sha256.Sum256(b)
	return h[:], err
}

// canonical says s is a UUID in its one lowercase form.
func canonical(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u.String() == s
}

// RunCleanup deletes the keys older than 24 hours now and then hourly until ctx is cancelled; a
// failure is logged and tried again at the next tick.
func (o *Order) RunCleanup(ctx context.Context) {
	tick := time.NewTicker(cleanupEvery)
	defer tick.Stop()
	for {
		if _, err := o.store.DeleteOldKeys(ctx); err != nil {
			o.log.WarnContext(ctx, "idempotency key cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// RunLoyalty expires the points lots past their date and then checks the books, daily until ctx is cancelled; a
// failure is logged and tried again at the next tick. A drift is logged as an error: it is a bug, not a state.
func (o *Order) RunLoyalty(ctx context.Context) {
	tick := time.NewTicker(loyaltyEvery)
	defer tick.Stop()
	for {
		if err := o.store.ExpirePoints(ctx); err != nil && ctx.Err() == nil {
			o.log.WarnContext(ctx, "points expiry failed", "error", err)
		}
		if ids, err := o.store.PointsDrift(ctx); err != nil && ctx.Err() == nil {
			o.log.WarnContext(ctx, "points reconciliation failed", "error", err)
		} else if len(ids) > 0 {
			o.log.ErrorContext(ctx, "points balance disagrees with lots or ledger", "users", ids)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// RunExpiry runs Expire every minute until ctx is cancelled; a failure is logged and tried again at the next tick.
func (o *Order) RunExpiry(ctx context.Context) {
	tick := time.NewTicker(expireEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := o.Expire(ctx); err != nil && ctx.Err() == nil {
				o.log.WarnContext(ctx, "order expiry failed", "error", err)
			}
		}
	}
}
