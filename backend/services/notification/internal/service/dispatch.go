// Package service holds notification's use case: sending the queued messages.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/sender"
)

// Store is the queue (repository.Notifications).
type Store interface {
	Claim(ctx context.Context, lease time.Duration) (model.Due, bool, error)
	Finish(ctx context.Context, d model.Due, o model.Outcome) (bool, error)
}

// Orders and Users are asked at the moment of sending, so nothing personal is kept here. Both say model.ErrNotFound when
// there is nobody to write to; any other error means "could not ask now".
type Orders interface {
	Notice(ctx context.Context, orderID string) (model.OrderNotice, error)
}

// Users says where to send an account's order messages, and whether it wants them.
type Users interface {
	Contact(ctx context.Context, userID string) (phone string, orderEnabled bool, err error)
}

// Limits bound a send. Lease must outlast one whole send (the provider's timeout and the two questions), or a second sender
// takes the message while the first is still at it.
type Limits struct {
	Lease, SendTimeout, RPCTimeout time.Duration
	MaxAttempts                    int32         // failed sends, the provider's fault, before DEAD
	MaxPendingAge                  time.Duration // a message not sent by then is DEAD (EXPIRED): too late to be useful
}

// Dispatcher sends the queued messages one at a time.
type Dispatcher struct {
	store  Store
	orders Orders
	users  Users
	send   sender.Sender
	lim    Limits
	now    func() time.Time
	log    *slog.Logger
}

// NewDispatcher checks the limits and returns the dispatcher.
func NewDispatcher(store Store, orders Orders, users Users, send sender.Sender, lim Limits, now func() time.Time, logger *slog.Logger) (*Dispatcher, error) {
	if lim.Lease <= lim.SendTimeout+2*lim.RPCTimeout {
		return nil, fmt.Errorf("lease %s must be longer than the send timeout %s plus two RPC timeouts of %s", lim.Lease, lim.SendTimeout, lim.RPCTimeout)
	}
	return &Dispatcher{store: store, orders: orders, users: users, send: send, lim: lim, now: now, log: logger}, nil
}

// Run sends until ctx ends, looking for more work every poll when there is none.
func (d *Dispatcher) Run(ctx context.Context, poll time.Duration) {
	for ctx.Err() == nil {
		did, err := d.Step(ctx)
		if err != nil {
			d.log.ErrorContext(ctx, "notification step failed", "error", err)
		}
		if !did || err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(poll):
			}
		}
	}
}

// Step takes one due message and settles it; false when none was due.
func (d *Dispatcher) Step(ctx context.Context) (bool, error) {
	due, ok, err := d.store.Claim(ctx, d.lim.Lease)
	if err != nil || !ok {
		return false, err
	}
	o := d.settle(ctx, due)
	if o.Status == model.Dead { // a person has to look: the log carries the order, never the phone
		d.log.ErrorContext(ctx, "notification is dead", "id", due.ID, "order_id", due.OrderID, "template", due.Template, "code", o.Code)
	}
	// Not ctx: a shutdown in the middle of a send must still record what became of it, or the message goes out twice.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d.lim.RPCTimeout)
	defer cancel()
	if mine, err := d.store.Finish(fctx, due, o); err != nil {
		return true, err
	} else if !mine {
		d.log.WarnContext(ctx, "notification taken over while sending: its result stands", "id", due.ID)
	}
	return true, nil
}

func (d *Dispatcher) settle(ctx context.Context, due model.Due) model.Outcome {
	skip := func(code string) model.Outcome { return model.Outcome{Status: model.Skipped, Code: code} }
	later := func(code string, err error) model.Outcome { // order or user could not be asked: the message is fine, so no attempt is used up
		d.log.WarnContext(ctx, "peer unavailable: the message waits", "id", due.ID, "code", code, "error", err) // a wrong service key shows here
		return model.Outcome{Status: model.Failed, Code: code, Delay: time.Minute}
	}
	if d.now().Sub(due.CreatedAt) > d.lim.MaxPendingAge {
		return model.Outcome{Status: model.Dead, Code: "EXPIRED"}
	}
	notice, err := d.orders.Notice(ctx, due.OrderID)
	switch {
	case errors.Is(err, model.ErrNotFound):
		return skip("NO_ORDER")
	case err != nil:
		return later("ORDER_UNAVAILABLE", err)
	case notice.UserID == "":
		return skip("NO_ACCOUNT")
	case due.Template == model.OrderConfirmed && notice.Status == "CANCELLED":
		return skip("SUPERSEDED") // confirmed, then cancelled before this was sent: telling them it is confirmed would mislead
	}
	phone, on, err := d.users.Contact(ctx, notice.UserID)
	switch {
	case errors.Is(err, model.ErrNotFound):
		return skip("NO_ACCOUNT")
	case err != nil:
		return later("USER_UNAVAILABLE", err)
	case !on:
		return skip("OPTED_OUT")
	}
	// shortcut: the reason travels as its code; the ZNS template (B8.2 has no real provider yet) will say it in words.
	params := map[string]string{"order_number": notice.Number, "total_vnd": strconv.FormatInt(notice.TotalVND, 10)}
	for k, v := range due.Params {
		params[k] = v
	}
	sendCtx, cancel := context.WithTimeout(ctx, d.lim.SendTimeout)
	defer cancel()
	id, err := d.send.Send(sendCtx, sender.Message{TrackingID: due.ID, Phone: phone, TemplateKey: due.Template, Locale: notice.Locale, Params: params})
	switch {
	case err == nil:
		return model.Outcome{Status: model.Sent, ProviderID: id}
	case errors.Is(err, sender.ErrPermanent):
		return model.Outcome{Status: model.Dead, Code: "REJECTED", CountAttempt: true}
	case due.Attempts+1 >= d.lim.MaxAttempts:
		return model.Outcome{Status: model.Dead, Code: "PROVIDER", CountAttempt: true}
	}
	return model.Outcome{Status: model.Failed, Code: "PROVIDER", Delay: backoff(due.Attempts), CountAttempt: true}
}

// backoff is 1 minute after the first failure, doubling each time, at most an hour.
func backoff(attempts int32) time.Duration {
	return min(time.Minute<<min(attempts, 6), time.Hour)
}
