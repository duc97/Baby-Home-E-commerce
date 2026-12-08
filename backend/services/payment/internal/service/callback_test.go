package service_test

import (
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/vnpay"
)

var terminal = vnpay.Client{TmnCode: "TMN", Secret: "secret"}

// ipn is what VNPay sends for the payment: our reference, an amount in its minor unit, the two status codes.
func ipn(ref string, minor int64, response, status, no string) string {
	q := url.Values{"vnp_TmnCode": {"TMN"}, "vnp_TxnRef": {ref}, "vnp_Amount": {strconv.FormatInt(minor, 10)},
		"vnp_ResponseCode": {response}, "vnp_TransactionStatus": {status}, "vnp_TransactionNo": {no}}
	q.Set("vnp_SecureHash", terminal.Sign(q))
	return q.Encode()
}

func TestCallbacks(t *testing.T) {
	pool, store, svc := setup(t)
	svc.WithVNPay(terminal, slog.New(slog.NewTextHandler(io.Discard, nil)))
	open := func(amount int64) (order, ref, id string) {
		order = uuid.NewString()
		p, err := svc.Create(ctx, order, "VNPAY", amount, time.Now().Add(10*time.Minute), model.Buyer{})
		if err != nil {
			t.Fatal(err)
		}
		return order, strings.ReplaceAll(p.ID, "-", ""), p.ID
	}
	reply := func(raw string) string {
		t.Helper()
		code, _, err := svc.Callback(ctx, "vnpay", raw)
		if err != nil {
			t.Fatalf("callback: %v", err)
		}
		return code
	}
	status := func(id string) string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	t.Run("a bad signature changes nothing and is kept", func(t *testing.T) {
		order, ref, id := open(5000)
		bad := strings.Replace(ipn(ref, 500000, "00", "00", "1"), "vnp_Amount=500000", "vnp_Amount=1", 1) // signed for another amount
		if code := reply(bad); code != "97" || status(id) != "PENDING" || events(t, pool, "payment.succeeded", order) != 0 {
			t.Errorf("code %s, status %s", code, status(id))
		}
		if count(t, pool, `SELECT count(*) FROM provider_callbacks WHERE NOT signature_valid AND received_at > now() - interval '1 minute'`) == 0 {
			t.Error("the callback is not kept")
		}
	})
	t.Run("the real callback three times and twice at once is one success", func(t *testing.T) {
		order, ref, id := open(5000)
		raw := ipn(ref, 500000, "00", "00", "14000001")
		done := make(chan string, 2)
		for range 2 {
			go func() { code, _, _ := svc.Callback(ctx, "vnpay", raw); done <- code }()
		}
		a, b := <-done, <-done
		if a+b != "0002" && a+b != "0200" || reply(raw) != "02" {
			t.Errorf("answers %s, %s", a, b)
		}
		if status(id) != "SUCCEEDED" || events(t, pool, "payment.succeeded", order) != 1 {
			t.Errorf("status %s, %d events", status(id), events(t, pool, "payment.succeeded", order))
		}
		if count(t, pool, `SELECT count(*) FROM payments WHERE id = $1 AND provider_transaction_no = '14000001'`, id) != 1 {
			t.Error("the gateway's transaction number is not kept")
		}
	})
	t.Run("a forged callback first does not shadow the real one", func(t *testing.T) {
		_, ref, id := open(5000)
		forged := url.Values{"vnp_TmnCode": {"TMN"}, "vnp_TxnRef": {ref}, "vnp_Amount": {"500000"}, "vnp_ResponseCode": {"00"}, "vnp_TransactionStatus": {"00"}, "vnp_SecureHash": {"00"}}
		if reply(forged.Encode()) != "97" || reply(ipn(ref, 500000, "00", "00", "2")) != "00" || status(id) != "SUCCEEDED" {
			t.Errorf("status %s", status(id))
		}
	})
	t.Run("a right signature with another amount confirms nothing", func(t *testing.T) {
		order, ref, id := open(5000)
		if code := reply(ipn(ref, 100, "00", "00", "3")); code != "04" || status(id) != "PENDING" || events(t, pool, "payment.succeeded", order) != 0 {
			t.Errorf("code %s, status %s", code, status(id))
		}
	})
	t.Run("an unknown payment", func(t *testing.T) {
		if code := reply(ipn("ffffffffffffffffffffffffffffffff", 100, "00", "00", "4")); code != "01" {
			t.Errorf("code %s", code)
		}
	})
	t.Run("cancels of two payments with transaction number 0 are both taken", func(t *testing.T) {
		_, ref1, id1 := open(5000)
		_, ref2, id2 := open(5000)
		if reply(ipn(ref1, 500000, "24", "02", "0")) != "00" || reply(ipn(ref2, 500000, "24", "02", "0")) != "00" || status(id1) != "FAILED" || status(id2) != "FAILED" {
			t.Errorf("statuses %s, %s", status(id1), status(id2))
		}
	})
	t.Run("a payment that is unfinished or suspect is not failed", func(t *testing.T) {
		for _, c := range [][2]string{{"00", "01"}, {"07", "07"}} {
			order, ref, id := open(5000)
			if code := reply(ipn(ref, 500000, c[0], c[1], "5")); code != "00" || status(id) != "PENDING" || events(t, pool, "payment.failed", order) != 0 {
				t.Errorf("%v: code %s, status %s", c, code, status(id))
			}
		}
	})
	t.Run("money that follows a failure is still a success", func(t *testing.T) {
		order, ref, id := open(5000)
		reply(ipn(ref, 500000, "24", "02", "0"))
		if code := reply(ipn(ref, 500000, "00", "00", "6")); code != "00" || status(id) != "SUCCEEDED" || events(t, pool, "payment.succeeded", order) != 1 {
			t.Errorf("code %s, status %s", code, status(id))
		}
	})
	t.Run("a failure after a success changes nothing", func(t *testing.T) {
		order, ref, id := open(5000)
		reply(ipn(ref, 500000, "00", "00", "7"))
		reply(ipn(ref, 500000, "24", "02", "0"))
		if status(id) != "SUCCEEDED" || events(t, pool, "payment.failed", order) != 0 {
			t.Errorf("status %s", status(id))
		}
	})
	t.Run("money that arrives after the order was cancelled is still recorded", func(t *testing.T) {
		order, ref, id := open(5000)
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, order, "ORDER_CANCELLED") }); err != nil || status(id) != "EXPIRED" {
			t.Fatalf("close: %v, %s", err, status(id))
		}
		if code := reply(ipn(ref, 500000, "00", "00", "8")); code != "00" || status(id) != "SUCCEEDED" || events(t, pool, "payment.succeeded", order) != 1 {
			t.Errorf("code %s, status %s", code, status(id))
		}
	})
	t.Run("a failure does not end a payment that is not open", func(t *testing.T) {
		order, ref, id := open(5000)
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.CloseOrder(ctx, tx, order, "ORDER_CANCELLED") }); err != nil {
			t.Fatal(err)
		}
		if code := reply(ipn(ref, 500000, "24", "02", "0")); code != "02" || status(id) != "EXPIRED" || events(t, pool, "payment.failed", order) != 0 {
			t.Errorf("code %s, status %s", code, status(id))
		}
	})
	t.Run("a wrong amount is kept as such", func(t *testing.T) {
		_, ref, id := open(5000)
		reply(ipn(ref, 100, "00", "00", "9"))
		if count(t, pool, `SELECT count(*) FROM provider_callbacks WHERE payment_id = $1 AND amount_matches = false`, id) != 1 {
			t.Error("no record of the mismatch")
		}
	})
}
