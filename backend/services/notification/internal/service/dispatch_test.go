package service_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/sender"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/notification/internal/service"
)

var t0 = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

// store is one message whose rows the dispatcher moves the way the database would.
type store struct {
	due   model.Due
	done  bool
	final model.Outcome
}

func (s *store) Claim(context.Context, time.Duration) (model.Due, bool, error) {
	if s.done {
		return model.Due{}, false, nil
	}
	s.due.Claims++
	return s.due, true, nil
}

func (s *store) Finish(_ context.Context, d model.Due, o model.Outcome) (bool, error) {
	s.final = o
	if o.CountAttempt {
		s.due.Attempts++
	}
	s.done = o.Status != model.Failed
	return d.Claims == s.due.Claims, nil
}

type orders struct {
	n   model.OrderNotice
	err error
}

func (o orders) Notice(context.Context, string) (model.OrderNotice, error) { return o.n, o.err }

type users struct {
	on  bool
	err error
}

func (u users) Contact(context.Context, string) (string, bool, error) {
	return "+84912345678", u.on, u.err
}

type provider struct {
	calls int
	got   sender.Message
	err   error
}

func (p *provider) Send(_ context.Context, m sender.Message) (string, error) {
	p.calls++
	p.got = m
	return "prov-1", p.err
}

var lim = service.Limits{Lease: 2 * time.Minute, SendTimeout: 10 * time.Second, RPCTimeout: 3 * time.Second, MaxAttempts: 8, MaxPendingAge: 24 * time.Hour}

func run(t *testing.T, tmpl string, o orders, u users, p *provider, age time.Duration) *store {
	t.Helper()
	s := &store{due: model.Due{ID: "n1", OrderID: "o1", Template: tmpl, Params: map[string]string{"reason": "OUT_OF_STOCK"}, CreatedAt: t0.Add(-age)}}
	d, err := service.NewDispatcher(s, o, u, p, lim, func() time.Time { return t0 }, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

var okOrder = orders{n: model.OrderNotice{UserID: "u1", Number: "NB-1", Status: "CONFIRMED", Locale: "en", TotalVND: 90000}}

func TestAMessageIsSentToTheShopperWithWhatTheEventAndTheOrderSay(t *testing.T) {
	p := &provider{}
	s := run(t, model.OrderCancelled, okOrder, users{on: true}, p, time.Minute)
	m := p.got
	if s.final.Status != model.Sent || s.final.ProviderID != "prov-1" || m.Phone != "+84912345678" || m.TrackingID != "n1" || m.Locale != "en" ||
		m.Params["order_number"] != "NB-1" || m.Params["total_vnd"] != "90000" || m.Params["reason"] != "OUT_OF_STOCK" {
		t.Errorf("%+v, %+v", s.final, m)
	}
}

// Nothing is sent when there is nobody to write to, or nothing true to say; and none of those is an error.
func TestAMessageThatShouldNotBeSentIsSkippedWithItsReason(t *testing.T) {
	cancelled := orders{n: model.OrderNotice{UserID: "u1", Status: "CANCELLED"}}
	for name, tc := range map[string]struct {
		tmpl string
		o    orders
		u    users
		want string
	}{
		"the order is gone":            {model.OrderCancelled, orders{err: model.ErrNotFound}, users{on: true}, "NO_ORDER"},
		"the account was deleted":      {model.OrderCancelled, orders{n: model.OrderNotice{}}, users{on: true}, "NO_ACCOUNT"},
		"the account is not active":    {model.OrderCancelled, okOrder, users{err: model.ErrNotFound}, "NO_ACCOUNT"},
		"the shopper turned ORDER off": {model.OrderCancelled, okOrder, users{on: false}, "OPTED_OUT"},
		"confirmed, then cancelled":    {model.OrderConfirmed, cancelled, users{on: true}, "SUPERSEDED"},
	} {
		p := &provider{}
		s := run(t, tc.tmpl, tc.o, tc.u, p, time.Minute)
		if s.final.Status != model.Skipped || s.final.Code != tc.want || p.calls != 0 {
			t.Errorf("%s: %+v, sent %d times; want SKIPPED %s and no send", name, s.final, p.calls, tc.want)
		}
	}
	// The cancelled message itself is still sent for a cancelled order.
	if p := (&provider{}); run(t, model.OrderCancelled, cancelled, users{on: true}, p, time.Minute).final.Status != model.Sent {
		t.Error("an order_cancelled message for a cancelled order must be sent")
	}
}

// An outage of order or user waits and tries again without using up an attempt: the message is fine.
func TestAnOutageOfOrderOrUserDoesNotUseUpAnAttempt(t *testing.T) {
	for name, tc := range map[string]struct {
		o orders
		u users
	}{"order down": {orders{err: errors.New("down")}, users{on: true}}, "user down": {okOrder, users{err: errors.New("down")}}} {
		s := run(t, model.OrderCancelled, tc.o, tc.u, &provider{}, time.Minute)
		if s.final.Status != model.Failed || s.final.CountAttempt || s.final.Delay <= 0 || s.due.Attempts != 0 {
			t.Errorf("%s: %+v, attempts %d", name, s.final, s.due.Attempts)
		}
	}
}

// A provider that always fails: exactly MaxAttempts sends, then DEAD, and never a ninth.
func TestAProviderThatAlwaysFailsEndsInDeadAfterTheLimitAndNeverMore(t *testing.T) {
	p := &provider{err: errors.New("provider down")}
	s := &store{due: model.Due{ID: "n1", OrderID: "o1", Template: model.OrderCancelled, CreatedAt: t0}}
	d, err := service.NewDispatcher(s, okOrder, users{on: true}, p, lim, func() time.Time { return t0 }, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	var last time.Duration
	for range 20 {
		if _, err := d.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		if s.final.Status == model.Failed {
			if s.final.Delay < last {
				t.Fatalf("the delay shrank from %s to %s", last, s.final.Delay)
			}
			last = s.final.Delay
		}
	}
	if p.calls != 8 || s.final.Status != model.Dead || s.final.Code != "PROVIDER" || last > time.Hour {
		t.Errorf("%d sends, %+v, longest wait %s; want 8 sends then DEAD, waits of at most an hour", p.calls, s.final, last)
	}
}

func TestARefusedMessageIsDeadAtOnceAndAnOldOneExpires(t *testing.T) {
	p := &provider{err: sender.ErrPermanent}
	if s := run(t, model.OrderCancelled, okOrder, users{on: true}, p, time.Minute); s.final.Status != model.Dead || s.final.Code != "REJECTED" || p.calls != 1 {
		t.Errorf("%+v, %d sends", s.final, p.calls)
	}
	p = &provider{}
	if s := run(t, model.OrderCancelled, okOrder, users{on: true}, p, 25*time.Hour); s.final.Status != model.Dead || s.final.Code != "EXPIRED" || p.calls != 0 {
		t.Errorf("%+v, %d sends", s.final, p.calls)
	}
}

func TestALeaseShorterThanASendIsRefused(t *testing.T) {
	short := lim
	short.Lease = 15 * time.Second // 10s send + 2 x 3s asking: 16s
	if _, err := service.NewDispatcher(&store{}, okOrder, users{}, &provider{}, short, time.Now, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("a lease that ends before a send can: another sender would take the message and send it twice")
	}
}

// The dev sender writes which message went out, and never the phone.
func TestTheLogSenderNeverWritesThePhone(t *testing.T) {
	var buf bytes.Buffer
	s := sender.Log{Logger: slog.New(slog.NewTextHandler(&buf, nil))}
	if _, err := s.Send(context.Background(), sender.Message{TrackingID: "n1", Phone: "+84912345678", TemplateKey: model.OrderConfirmed, Locale: "vi"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "84912345678") || !strings.Contains(buf.String(), "n1") {
		t.Errorf("log: %s", buf.String())
	}
}
