package service_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

func TestStaffOrdersPageThroughOrdersOfOneInstant(t *testing.T) {
	e := newEnv(t).sub(t)
	// RETURN_REQUESTED is no order's status yet, so these 120 are the whole list; one placed_at, so only the id tells them apart.
	e.exec(`INSERT INTO orders (id, order_number, status, payment_method, subtotal, total, ship_recipient_name, ship_phone_e164, ship_province_code,
	          ship_ward_code, ship_street_line, ship_address_text, locale, placed_at)
	        SELECT gen_random_uuid(), 'T' || g || substr(md5(random()::text), 1, 6), 'RETURN_REQUESTED', 'COD', 1000, 1000, 'n', '+84900000000', '01', '001', 's', 'a', 'vi', '2026-01-01'
	        FROM generate_series(1, 120) g`)
	seen, token := map[string]bool{}, ""
	for pages := 0; pages < 4; pages++ {
		os, next, err := e.svc.Orders(ctx, "RETURN_REQUESTED", token)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range os {
			if seen[o.ID] {
				t.Fatalf("order %s on two pages", o.ID)
			}
			seen[o.ID] = true
		}
		if token = next; token == "" {
			break
		}
	}
	if len(seen) != 120 {
		t.Errorf("the pages held %d orders, want 120", len(seen))
	}
	for _, bad := range []struct{ status, token string }{{"", ""}, {"SHIPPING", ""}, {"CONFIRMED", "garbage"}} {
		if _, _, err := e.svc.Orders(ctx, bad.status, bad.token); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%+v: %v, want INVALID_ARGUMENT", bad, err)
		}
	}
}

func TestAStaffOrderShowsItsRecipientLinesHistoryAndShipmentButTheListDoesNotShowTheRecipient(t *testing.T) {
	e := newEnv(t).sub(t)
	o := e.place("COD")
	if _, err := e.ship(uuid.New(), o.ID, "T1"); err != nil {
		t.Fatal(err)
	}
	d, err := e.svc.StaffOrder(ctx, o.ID)
	if err != nil || d.Number != o.Number || d.Status != "CONFIRMED" || d.Tracking != "T1" || d.Carrier != "GHN" || d.CODAmount != o.Total ||
		d.Phone == "" || d.Address == "" || len(d.Lines) != len(o.Lines) || len(d.History) == 0 || d.History[len(d.History)-1].To != "CONFIRMED" {
		t.Fatalf("detail %+v, %v", d, err)
	}
	os, _, err := e.svc.Orders(ctx, "CONFIRMED", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range os {
		if l.ID == o.ID && (l.Carrier != "GHN" || l.ShipmentStatus != "CREATED" || l.Phone != "" || l.Tracking != "") {
			t.Errorf("list row %+v", l)
		}
	}
	if _, err := e.svc.StaffOrder(ctx, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown order: %v", err)
	}
	if _, err := e.svc.StaffOrder(ctx, "x"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("bad id: %v", err)
	}
}

func TestRevealingAnOrdersContactIsAudited(t *testing.T) {
	e := newEnv(t).sub(t)
	o := e.place("COD")
	staff := uuid.New()
	d, err := e.svc.StaffContact(ctx, staff, o.ID)
	if err != nil || d.Phone == "" || d.Address == "" {
		t.Fatalf("contact %+v, %v", d, err)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'pii.reveal' AND entity_type = 'order' AND entity_id = $1 AND actor_user_id = $2`, o.ID, staff); n != 1 {
		t.Errorf("%d reveal audit rows, want 1", n)
	}
	if _, err := e.svc.StaffContact(ctx, staff, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown order: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'pii.reveal'`); n != 1 {
		t.Errorf("%d reveal rows after a miss, want still 1", n)
	}
}
