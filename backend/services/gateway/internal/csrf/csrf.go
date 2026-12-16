// Package csrf signs and checks the CSRF token of a cookie-authenticated browser session
// (docs/backend-steps.html B4.4).
//
// The token is nonce + "." + HMAC(key, "csrf\x00" + sid + "\x00" + nonce), where sid is the
// session id in the HttpOnly access token. The __Host-csrf cookie only delivers the token to page
// scripts; the protection is the MAC: a page that can make the browser send the victim's session
// cookie (a sibling subdomain that plants its own csrf cookie) cannot compute a MAC for that session.
// Nothing is stored: a fresh nonce is drawn on every issue.
package csrf

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// The cookie that delivers the token to scripts and the header they send it back in.
const (
	CookieName = "__Host-csrf"
	HeaderName = "X-CSRF-Token"

	keySize   = 32
	nonceSize = 16
	// 16 bytes -> 22 characters, 32 bytes -> 43, plus the dot.
	tokenLen = 22 + 1 + 43
)

var b64 = base64.RawURLEncoding.Strict()

// Keys are the signing keys: the first signs, all verify, so a key can be rotated in and out.
type Keys [][]byte

// ParseKeys reads one 64-hex-character key per line (blank lines ignored). Errors name the line, never the content.
func ParseKeys(text string) (Keys, error) {
	var keys Keys
	for i, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		k, err := hex.DecodeString(line)
		if err != nil || len(k) != keySize {
			return nil, fmt.Errorf("csrf key line %d: want %d hex-encoded bytes", i+1, keySize)
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil, errors.New("no csrf key: want one hex-encoded 32-byte key per line")
	}
	return keys, nil
}

func mac(key []byte, sid string, nonce []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("csrf\x00" + sid + "\x00"))
	h.Write(nonce)
	return h.Sum(nil)
}

// Issue returns a token for the session sid, signed with the first key.
func (k Keys) Issue(sid string) (string, error) {
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return b64.EncodeToString(nonce) + "." + b64.EncodeToString(mac(k[0], sid, nonce)), nil
}

// Valid reports whether token is a token for sid signed by any key.
func (k Keys) Valid(sid, token string) bool {
	if len(token) != tokenLen || token[22] != '.' {
		return false
	}
	nonce, err1 := b64.DecodeString(token[:22])
	sum, err2 := b64.DecodeString(token[23:])
	if err1 != nil || err2 != nil {
		return false
	}
	for _, key := range k {
		if hmac.Equal(sum, mac(key, sid, nonce)) {
			return true
		}
	}
	return false
}

// Check is the whole request-side test for a cookie-authenticated request of session sid: the
// header is present and equals the cookie (a cheap extra, not the protection), its MAC is valid for
// sid, and a browser that says where the request came from says same-origin. A client that sends no
// Sec-Fetch-Site passes that part; the MAC still protects it.
func (k Keys) Check(r *http.Request, sid string) bool {
	h := r.Header.Get(HeaderName)
	c, err := r.Cookie(CookieName)
	if sid == "" || h == "" || err != nil || c.Value != h {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	return k.Valid(sid, h)
}
