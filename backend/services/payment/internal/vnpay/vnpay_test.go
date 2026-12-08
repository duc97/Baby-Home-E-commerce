package vnpay_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/payment/internal/vnpay"
)

var c = vnpay.Client{TmnCode: "TMN", Secret: "secret", PayURL: "https://pay.example/vpcpay", ReturnURL: "https://shop.example/return"}

func parse(t *testing.T, raw string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

func TestPayURLIsSignedInVNDTimesHundredAndVietnamTime(t *testing.T) {
	now := time.Date(2026, 11, 5, 16, 50, 0, 0, time.UTC) // 23:50 in Vietnam, 10 minutes before the day turns
	q := parse(t, c.Pay("0192e5f0-aaaa-7000-8000-000000000001", 150000, "203.0.113.7", "vi", now, now.Add(10*time.Minute)))
	if q.Get("vnp_Amount") != "15000000" || q.Get("vnp_TxnRef") != "0192e5f0aaaa70008000000000000001" ||
		q.Get("vnp_CreateDate") != "20261105235000" || q.Get("vnp_ExpireDate") != "20261106000000" || q.Get("vnp_Locale") != "vn" {
		t.Errorf("query: %v", q)
	}
	if q.Get("vnp_IpAddr") != "203.0.113.7" {
		t.Errorf("ip: %v", q)
	}
	if en := parse(t, c.Pay("0192e5f0-aaaa-7000-8000-000000000001", 1, "", "en", now, now)); en.Get("vnp_Locale") != "en" || en.Has("vnp_IpAddr") {
		t.Errorf("english, no address: %v", en)
	}
	// the signature is the one Verify accepts for these parameters
	if cb, ok := c.Verify(q); !ok || cb.Minor != 15000000 {
		t.Errorf("own URL does not verify: %+v, %v", cb, ok)
	}
}

func TestVerify(t *testing.T) {
	// build an IPN the way VNPay does: the same parameters, signed by the terminal's secret
	ipn := func(mutate func(url.Values), secret string) url.Values {
		q := url.Values{"vnp_TmnCode": {"TMN"}, "vnp_TxnRef": {"abc"}, "vnp_Amount": {"500000"}, "vnp_ResponseCode": {"00"}, "vnp_TransactionStatus": {"00"}, "vnp_TransactionNo": {"1"}}
		mutate(q)
		q.Set("vnp_SecureHash", vnpay.Client{Secret: secret}.Sign(q))
		return q
	}
	cases := []struct {
		name         string
		q            url.Values
		ok           bool
		paid, failed bool
	}{
		{"paid", ipn(func(url.Values) {}, "secret"), true, true, false},
		{"wrong secret", ipn(func(url.Values) {}, "other"), false, false, false},
		{"another terminal", ipn(func(q url.Values) { q.Set("vnp_TmnCode", "OTHER") }, "secret"), false, false, false},
		{"cancelled by the shopper", ipn(func(q url.Values) {
			q.Set("vnp_ResponseCode", "24")
			q.Set("vnp_TransactionStatus", "02")
			q.Set("vnp_TransactionNo", "0")
		}, "secret"), true, false, true},
		{"failed at the bank", ipn(func(q url.Values) { q.Set("vnp_ResponseCode", "51"); q.Set("vnp_TransactionStatus", "02") }, "secret"), true, false, true},
		{"cancelled, status not given", ipn(func(q url.Values) { q.Set("vnp_ResponseCode", "24"); q.Del("vnp_TransactionStatus") }, "secret"), true, false, true},
		{"unfinished", ipn(func(q url.Values) { q.Set("vnp_ResponseCode", "00"); q.Set("vnp_TransactionStatus", "01") }, "secret"), true, false, false},
		{"suspect", ipn(func(q url.Values) { q.Set("vnp_ResponseCode", "07"); q.Set("vnp_TransactionStatus", "07") }, "secret"), true, false, false},
		{"no signature", url.Values{"vnp_TmnCode": {"TMN"}, "vnp_ResponseCode": {"00"}, "vnp_TransactionStatus": {"00"}}, false, false, false},
		{"a signature that is not hex", ipn(func(url.Values) {}, "secret"), false, false, false},
	}
	cases[len(cases)-1].q.Set("vnp_SecureHash", "zz")
	for _, tc := range cases {
		cb, ok := c.Verify(tc.q)
		if ok != tc.ok || cb.Paid != tc.paid || cb.Failed != tc.failed {
			t.Errorf("%s: ok=%v paid=%v failed=%v", tc.name, ok, cb.Paid, cb.Failed)
		}
	}
	good, _ := c.Verify(ipn(func(url.Values) {}, "secret"))
	if good.TxnRef != "abc" || good.TransactionNo != "1" || good.ResponseCode != "00" || good.Minor != 500000 {
		t.Errorf("fields: %+v", good)
	}
	if odd, ok := c.Verify(ipn(func(q url.Values) { q.Set("vnp_Amount", "12x") }, "secret")); !ok || odd.Minor != -1 {
		t.Errorf("an amount that is no number: %+v, %v", odd, ok)
	}
	// a changed amount breaks the signature
	q := ipn(func(url.Values) {}, "secret")
	q.Set("vnp_Amount", "1")
	if _, ok := c.Verify(q); ok {
		t.Error("a tampered amount verifies")
	}
}
