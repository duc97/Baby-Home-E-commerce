// Package vnpay builds VNPay's payment URL and checks the signature of what VNPay sends back (IPN). Pure, no I/O.
// shortcut: written from VNPay's v2.1.0 payment guide as remembered, not against the current merchant documents or a
// sandbox account; check both before the method is switched on (docs/backend-steps.html B7.2).
package vnpay

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Client is one merchant's terminal.
type Client struct {
	TmnCode, Secret, PayURL, ReturnURL string
}

// zone is Vietnam's time, which VNPay's dates are in (no tzdata in the distroless image, so not LoadLocation).
var zone = time.FixedZone("+07", 7*3600)

const layout = "20060102150405"

// txnRef is the payment's id as VNPay's vnp_TxnRef (alphanumeric, at most 100 characters).
func txnRef(paymentID string) string { return strings.ReplaceAll(paymentID, "-", "") }

// Pay returns the address (amountVND is an order total, far below the point where ×100 overflows) the shopper is sent to. The order id is its own: VNPay prints vnp_OrderInfo to the shopper.
func (c Client) Pay(paymentID string, amountVND int64, ip, locale string, now, expires time.Time) string {
	if locale != "en" {
		locale = "vn"
	}
	q := url.Values{
		"vnp_Version": {"2.1.0"}, "vnp_Command": {"pay"}, "vnp_TmnCode": {c.TmnCode}, "vnp_CurrCode": {"VND"},
		"vnp_Amount": {strconv.FormatInt(amountVND*100, 10)}, "vnp_TxnRef": {txnRef(paymentID)},
		"vnp_OrderInfo": {"Thanh toan don hang"}, "vnp_OrderType": {"other"}, "vnp_Locale": {locale},
		"vnp_ReturnUrl": {c.ReturnURL}, "vnp_IpAddr": {ip},
		"vnp_CreateDate": {now.In(zone).Format(layout)}, "vnp_ExpireDate": {expires.In(zone).Format(layout)},
	}
	return c.PayURL + "?" + encode(q) + "&vnp_SecureHash=" + c.Sign(q)
}

// Callback is what an IPN says once its signature is good.
type Callback struct {
	TxnRef, TransactionNo, ResponseCode, TransactionStatus string
	Minor                                                  int64 // vnp_Amount as sent (VND × 100), -1 when it is not a number: compare it with the order total × 100
	Paid                                                   bool  // both codes are "00"
	Failed                                                 bool  // an explicit failure; "01" (unfinished), "07" (suspect) and unknown codes are neither
}

// Verify checks the signature and the terminal; false when either is wrong. Anything else the query holds is read as it is.
func (c Client) Verify(q url.Values) (Callback, bool) {
	given, _ := hex.DecodeString(q.Get("vnp_SecureHash"))
	rest := url.Values{}
	for k, v := range q {
		if k != "vnp_SecureHash" && k != "vnp_SecureHashType" {
			rest[k] = v
		}
	}
	want, _ := hex.DecodeString(c.Sign(rest))
	if !hmac.Equal(given, want) || q.Get("vnp_TmnCode") != c.TmnCode {
		return Callback{}, false
	}
	minor, err := strconv.ParseInt(q.Get("vnp_Amount"), 10, 64)
	if err != nil {
		minor = -1
	}
	cb := Callback{
		TxnRef: q.Get("vnp_TxnRef"), TransactionNo: q.Get("vnp_TransactionNo"), ResponseCode: q.Get("vnp_ResponseCode"),
		TransactionStatus: q.Get("vnp_TransactionStatus"), Minor: minor,
	}
	cb.Paid = cb.ResponseCode == "00" && cb.TransactionStatus == "00"
	// 24: the shopper cancelled; 02: the transaction failed. Both are final at VNPay.
	cb.Failed = !cb.Paid && (cb.TransactionStatus == "02" || cb.ResponseCode == "24")
	return cb, true
}

// encode is the signed form: keys sorted, values URL-encoded, empty values left out.
func encode(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		if q.Get(k) != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + url.QueryEscape(q.Get(k))
	}
	return strings.Join(parts, "&")
}

// Sign is the hex HMAC-SHA512 of the parameters in their signed form, without vnp_SecureHash.
func (c Client) Sign(q url.Values) string {
	m := hmac.New(sha512.New, []byte(c.Secret))
	m.Write([]byte(encode(q)))
	return hex.EncodeToString(m.Sum(nil))
}
