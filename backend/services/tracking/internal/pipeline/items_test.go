package pipeline_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	analyticsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/analytics/v1"
	catalogv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/catalog/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/tracking/internal/pipeline"
)

func productChanged(t testing.TB, pid string) []byte {
	t.Helper()
	b, err := proto.Marshal(&catalogv1.ProductChanged{EventId: uuid.NewString(), OccurredAt: timestamppb.Now(), ProductId: pid, Status: "ACTIVE",
		NameVi: "Sữa", SlugVi: "sua", NameEn: "Milk", SlugEn: "milk", CategoryId: uuid.NewString(), BrandId: uuid.NewString(),
		AgeMinMonths: 6, AgeMaxMonths: 12, ListPriceVnd: 100000, SalePriceVnd: 90000, InStock: true})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A product's state is written as it is to catalog-items.v1, keyed by the product id; nothing about a person is in it, so no consent is asked.
func TestItems(t *testing.T) {
	ctx := context.Background()
	pid := uuid.NewString()
	k := &fakeKafka{}
	if err := processor(k, fakeConsents{}).Handle(ctx, "catalog.product_changed", "m", productChanged(t, pid)); err != nil {
		t.Fatal(err)
	}
	if len(k.recs) != 1 || k.recs[0].Topic != pipeline.TopicItems || string(k.recs[0].Key) != pid {
		t.Fatalf("records %+v", k.recs)
	}
	var got analyticsv1.ItemRecord
	if err := proto.Unmarshal(k.recs[0].Value, &got); err != nil {
		t.Fatal(err)
	}
	if got.ProductId != pid || got.Status != "ACTIVE" || got.NameVi != "Sữa" || got.SlugEn != "milk" || got.AgeMinMonths != 6 || got.AgeMaxMonths != 12 ||
		got.ListPriceVnd != 100000 || got.SalePriceVnd != 90000 || !got.InStock || got.OccurredAt == nil || got.EventId == "" || got.CategoryId == "" || got.BrandId == "" {
		t.Fatalf("record %v", &got)
	}

	t.Run("a message without a product is dead-lettered", func(t *testing.T) {
		k := &fakeKafka{}
		if err := processor(k, fakeConsents{}).Handle(ctx, "catalog.product_changed", "m", productChanged(t, "")); err != nil {
			t.Fatal(err)
		}
		if got := k.topics(); len(got) != 1 || got[0] != pipeline.TopicDLQ {
			t.Errorf("topics %v, want the dead-letter topic", got)
		}
	})
}
