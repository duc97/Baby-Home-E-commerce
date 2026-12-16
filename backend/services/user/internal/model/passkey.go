package model

import (
	"errors"
	"time"
)

// Staff sign-in (B4.6b): passkey only, ceremonies and sessions live in the cache for these lifetimes.
const (
	// PurposeEnrollPasskey binds an OTP to enrolling a passkey (part of the code's HMAC, like the other purposes).
	PurposeEnrollPasskey = "ENROLL_PASSKEY"
	EnrollCodeTTL        = 15 * time.Minute
	CeremonyTTL          = 5 * time.Minute
	AdminSessionIdle     = 30 * time.Minute // renewed by every refresh
	AdminSessionMax      = 8 * time.Hour    // from sign-in, however active
	StepUpTTL            = 2 * time.Minute  // begin to consume (docs/admin-security-plan.html P2)
	StepUpStrikes        = 5                // wrong signatures in a row that end the session
)

// ErrStepUp means a dangerous write has no matching, verified, unspent step-up (STEP_UP_REQUIRED).
var ErrStepUp = errors.New("step-up required")

// ErrAdminAuth is the one answer to every refused enrollment, sign-in or refresh: a client learns
// nothing about which part was wrong.
var ErrAdminAuth = errors.New("sign-in failed")

// ErrExists means that authenticator is already enrolled (credential ids are unique).
var ErrExists = errors.New("passkey exists")

// Passkey is what is stored of a staff member's WebAuthn credential and what its check needs.
type Passkey struct {
	CredentialID, PublicKey     []byte
	SignCount                   uint32
	BackupEligible, BackupState bool
}

// PasskeyInfo is what the owner sees of a passkey (P4): no key material.
type PasskeyInfo struct {
	ID, Label                   string
	CreatedAt                   time.Time
	LastUsedAt                  *time.Time
	BackupEligible, BackupState bool
}
