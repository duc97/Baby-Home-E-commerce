// Package model holds user's types and rules; it depends on nothing but the standard library.
package model

import (
	"errors"
	"fmt"
	"time"
)

// The OTP limits (docs/backend-steps.html B4.1). Estimates until real traffic is measured.
const (
	RequestIDLen    = 32 // hex characters: 128 bits
	OTPTTL          = 5 * time.Minute
	MaxAttempts     = 5 // wrong codes on one request before it is dead
	Cooldown        = 60 * time.Second
	PhoneSendsPerHr = 5
	// NonSignInSendsPerHr: a person deletes an account once; 2 leaves room for a lost message and no more for an attacker with a stolen session.
	NonSignInSendsPerHr = 2
	IPRequestsPerHr     = 10
	PasswordTriesPerHr  = 10   // password checks on one phone
	CaptchaTokenMax     = 2048 // Cloudflare's documented limit
	PurposeSignIn       = "SIGN_IN"
	// PurposeResetPassword binds a code to setting a new password, like PurposeDeleteAccount to a deletion.
	PurposeResetPassword = "RESET_PASSWORD"
	// PurposeDeleteAccount binds a code to deleting an account: it is part of the code's HMAC, so
	// a sign-in code does not verify a deletion and the other way round.
	PurposeDeleteAccount = "DELETE_ACCOUNT"
	CaptchaAction        = "otp"
)

// Sentinel errors; the handler maps each to one connect code.
var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrCaptcha         = errors.New("captcha refused")
	ErrExpired         = errors.New("otp request expired or used up")
	ErrInvalidCode     = errors.New("wrong code")
	ErrAccountLocked   = errors.New("account locked")
	// ErrAccountNotFound: a login code for a phone whose account is gone. ErrAccountExists: a sign-up for a phone that has one.
	ErrAccountNotFound = errors.New("account not found")
	ErrAccountExists   = errors.New("account exists")
	// ErrInvalidCredentials is the one answer to a login whose phone is unknown or whose password is wrong or unset.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrWeakPassword: the password breaks the 10-128 character rule (password.Valid).
	ErrWeakPassword = errors.New("weak password")
	// ErrUnavailable: a dependency the limits need is down. Nothing is sent (fail closed).
	ErrUnavailable = errors.New("unavailable")
	// ErrTryLater: the captcha verifier or the sender failed. Not the service's health (an attacker
	// with a captcha can provoke it), so the gateway must not count it against the breaker.
	ErrTryLater = errors.New("try later")
)

// RateLimited is any limit, the hourly budget or a block; After is when to try again.
type RateLimited struct{ After time.Duration }

func (e RateLimited) Error() string { return fmt.Sprintf("rate limited, retry after %s", e.After) }

// StoreResult is what the OTP store says about a new request; the numbers are otp_store.lua's.
type StoreResult int

// The results of storing an OTP.
const (
	Stored StoreResult = iota
	CoolingDown
	PhoneCapped
)

// VerifyResult is what the OTP store says about a code; the numbers are otp_verify.lua's.
type VerifyResult int

// The results of checking a code.
const (
	Verified VerifyResult = iota
	NoRequest
	WrongCode
)

// User is the part of an account sign-in needs.
type User struct {
	ID     string
	Status string // ACTIVE, LOCKED or DELETED
}

// AuthMode is what a code is for.
type AuthMode int

// The three things a code can be for: logging in, creating an account, setting a new password.
const (
	ModeLogin AuthMode = iota + 1
	ModeSignUp
	ModeReset
)

// NewAccount is what a sign-up writes besides the phone: the trimmed name and the argon2id hash.
type NewAccount struct {
	FullName     string
	PasswordHash string
}

// Credentials is what a sign-in check reads of an account; PasswordHash is "" when it has none.
type Credentials struct {
	UserID       string
	Status       string
	PasswordHash string
}
