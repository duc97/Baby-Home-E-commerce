package model

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Refresh token lifetimes (docs/backend-steps.html B4.3): a sign-in lasts one week and then the
// shopper signs in again with a new OTP, however often it was refreshed. The two are equal, so
// the cap is what ends a family; they stay separate so a sliding window can come back.
const (
	RefreshTTL       = 7 * 24 * time.Hour
	RefreshFamilyCap = 7 * 24 * time.Hour
)

// ErrInvalidToken is the one answer for every refresh token that is not honoured: unknown,
// malformed, expired, used, revoked, or of an account that is not active (locked or deleted). Reuse looks the same on purpose.
var ErrInvalidToken = errors.New("invalid refresh token")

// ReuseError is a used or revoked token presented again; the family has been revoked. The service
// logs it and answers ErrInvalidToken.
type ReuseError struct {
	FamilyID, TokenID string
	Since             time.Duration // since the token was used (or revoked)
}

func (*ReuseError) Error() string { return ErrInvalidToken.Error() }

// RefreshExpiry is when a token issued at now in the family dies: now+RefreshTTL, but never past
// RefreshFamilyCap after the sign-in, whose time is the timestamp of the family's UUIDv7. An id that is
// not a UUIDv7 yields now: the token is born expired, which fails closed.
func RefreshExpiry(familyID string, now time.Time) time.Time {
	exp := now.Add(RefreshTTL)
	if len(familyID) < 13 {
		return now
	}
	ms, err := strconv.ParseUint(strings.ReplaceAll(familyID[:13], "-", ""), 16, 64) // first 48 bits
	if err != nil {
		return now
	}
	if c := time.UnixMilli(int64(ms)).Add(RefreshFamilyCap); c.Before(exp) { // #nosec G115 -- 48 bits
		return c
	}
	return exp
}
