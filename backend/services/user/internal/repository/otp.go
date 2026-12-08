// Package repository is the only code that talks to Postgres and to the OTP store (the cache).
package repository

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

//go:embed otp_ip.lua
var ipSrc string

//go:embed otp_store.lua
var storeSrc string

//go:embed otp_verify.lua
var verifySrc string

var (
	ipScript     = cache.NewScript(ipSrc)
	storeScript  = cache.NewScript(storeSrc)
	verifyScript = cache.NewScript(verifySrc)
)

// OTPStore keeps OTPs and their limits in the cache. Keys are database-design.md §7.2's: `otp:`
// then the kind. It never sees a phone number, only its keyed hash.
type OTPStore struct{ c *cache.Client }

// NewOTPStore uses c.
func NewOTPStore(c *cache.Client) *OTPStore { return &OTPStore{c: c} }

// AllowIP counts a request from ip (an address, or a /64 prefix) and reports whether it is within the hourly limit.
func (s *OTPStore) AllowIP(ctx context.Context, ip string) (bool, error) {
	r, err := s.c.Int(ctx, ipScript, []string{"otp:ip:" + ip}, model.IPRequestsPerHr, 3600)
	if err != nil {
		return false, fmt.Errorf("otp ip limit: %w", err)
	}
	return r == 0, nil
}

// Store saves the OTP under requestID unless the phone is cooling down or at its hourly cap.
// purpose is kept in the hash for whoever reads the cache; the separation of purposes is the
// code's HMAC (verify does not look at it).
func (s *OTPStore) Store(ctx context.Context, purpose, requestID, phoneHash, codeHMAC string) (model.StoreResult, error) {
	// Sign-in keeps its keys and cap; every other purpose has its own counters (and a smaller cap), so
	// one purpose cannot use up another's sends: a stolen session spamming deletion codes must not lock the owner out of sign-in.
	seg, limit := "", model.PhoneSendsPerHr
	if purpose != model.PurposeSignIn {
		seg, limit = purpose+":", model.NonSignInSendsPerHr
	}
	r, err := s.c.Int(ctx, storeScript,
		[]string{"otp:phone:" + seg + phoneHash, "otp:cooldown:" + seg + phoneHash, "otp:" + requestID},
		limit, 3600, int(model.Cooldown.Seconds()), int(model.OTPTTL.Seconds()), phoneHash, codeHMAC, purpose)
	if err != nil {
		return 0, fmt.Errorf("otp store: %w", err)
	}
	return model.StoreResult(r), nil
}

// Verify checks codeHMAC against requestID's OTP, counting the attempt.
func (s *OTPStore) Verify(ctx context.Context, requestID, phoneHash, codeHMAC string) (model.VerifyResult, error) {
	r, err := s.c.Int(ctx, verifyScript,
		[]string{"otp:" + requestID}, phoneHash, codeHMAC, model.MaxAttempts)
	if err != nil {
		return 0, fmt.Errorf("otp verify: %w", err)
	}
	return model.VerifyResult(r), nil
}
