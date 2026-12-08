package handler_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/order/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/handler"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/catalog/internal/model"
)

type msg struct {
	jetstream.Msg
	data []byte
}

func (m msg) Data() []byte { return m.data }

type ender struct {
	id, sku string
	err     error
}

func (e *ender) EndFlashSale(_ context.Context, id, sku string) error {
	e.id, e.sku = id, sku
	return e.err
}

func TestFlashSaleEndedEvent(t *testing.T) {
	good, _ := proto.Marshal(&eventsv1.FlashSaleEnded{FlashSaleId: "fs", SkuId: "sku"})
	noID, _ := proto.Marshal(&eventsv1.FlashSaleEnded{SkuId: "sku"})
	boom := errors.New("boom")
	for name, tc := range map[string]struct {
		data    []byte
		err     error
		wantErr bool
		id, sku string
	}{
		"good":           {data: good, id: "fs", sku: "sku"},
		"no sale id":     {data: noID, wantErr: true},
		"garbage":        {data: []byte{0xff, 0xff}, wantErr: true},
		"use case fails": {data: good, err: boom, wantErr: true, id: "fs", sku: "sku"},
	} {
		e := &ender{err: tc.err}
		err := handler.FlashSaleEnded(e)(context.Background(), nil, msg{data: tc.data})
		if (err != nil) != tc.wantErr || e.id != tc.id || e.sku != tc.sku {
			t.Errorf("%s: err %v, ended %q/%q, want error=%v and %q/%q", name, err, e.id, e.sku, tc.wantErr, tc.id, tc.sku)
		}
	}
}

type restocker struct {
	id  string
	err error
}

func (r *restocker) Restock(_ context.Context, id string) error {
	r.id = id
	return r.err
}

func TestOrderCancelledEventPutsTheStockBack(t *testing.T) {
	good, _ := proto.Marshal(&eventsv1.OrderCancelled{OrderId: "o1", Reason: "PAYMENT_EXPIRED"})
	noID, _ := proto.Marshal(&eventsv1.OrderCancelled{})
	for name, tc := range map[string]struct {
		data    []byte
		err     error
		wantErr bool
		id      string
	}{
		"good":                  {data: good, id: "o1"},
		"never committed":       {data: good, err: model.ErrNotFound, id: "o1"}, // nothing was sold, nothing to put back
		"no order id":           {data: noID, wantErr: true},
		"garbage":               {data: []byte{0xff, 0xff}, wantErr: true},
		"restock fails (retry)": {data: good, err: errors.New("boom"), wantErr: true, id: "o1"},
	} {
		r := &restocker{err: tc.err}
		err := handler.OrderCancelled(r)(context.Background(), nil, msg{data: tc.data})
		if (err != nil) != tc.wantErr || r.id != tc.id {
			t.Errorf("%s: err %v, restocked %q, want error=%v and %q", name, err, r.id, tc.wantErr, tc.id)
		}
	}
}

func TestOrderReturnedEventPutsTheStockBack(t *testing.T) {
	good, _ := proto.Marshal(&eventsv1.OrderReturned{OrderId: "o1"})
	noID, _ := proto.Marshal(&eventsv1.OrderReturned{})
	for name, tc := range map[string]struct {
		data    []byte
		err     error
		wantErr bool
		id      string
	}{
		"good":            {data: good, id: "o1"},
		"never committed": {data: good, err: model.ErrNotFound, id: "o1"},
		"no order id":     {data: noID, wantErr: true},
		"restock fails":   {data: good, err: errors.New("boom"), wantErr: true, id: "o1"},
	} {
		r := &restocker{err: tc.err}
		err := handler.OrderReturned(r)(context.Background(), nil, msg{data: tc.data})
		if (err != nil) != tc.wantErr || r.id != tc.id {
			t.Errorf("%s: err %v, restocked %q, want error=%v and %q", name, err, r.id, tc.wantErr, tc.id)
		}
	}
}
