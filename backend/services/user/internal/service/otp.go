// Package service is user's business logic: OTP sign-in. It knows no transport and no database.
package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	pwd "github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/password"
)

// OTPStore is the cache side of the limits and the codes (repository.OTPStore). Any error means
// the cache cannot be trusted, and the caller refuses: these limits fail closed.
type OTPStore interface {
	AllowIP(ctx context.Context, ip string, limit int) (bool, error)
	Store(ctx context.Context, purpose, requestID, phoneHash, codeHMAC string, t model.Tunables) (model.StoreResult, error)
	Verify(ctx context.Context, requestID, phoneHash, codeHMAC string, maxAttempts int) (model.VerifyResult, error)
}

// Users is the Postgres side (repository.Users).
type Users interface {
	FindOrCreate(ctx context.Context, id, phone, termsVersion string, create *model.NewAccount) (u model.User, created bool, err error)
	RecordLogin(ctx context.Context, userID, anonymousID string, at time.Time) error
	Credentials(ctx context.Context, phone string) (c model.Credentials, found bool, err error)
	SetPassword(ctx context.Context, phone, hash string, now time.Time) (userID string, err error)
	ConsumeBudget(ctx context.Context, hour time.Time, limit int) (sent int, ok bool, err error)
}

// Captcha checks a Turnstile token for the shopper at ip: model.ErrCaptcha when it is refused,
// any other error when the check could not be made.
type Captcha interface {
	Verify(ctx context.Context, token, ip string) error
}

// Sender delivers a code (Strategy, docs/backend-plan.html §10.2: Zalo ZNS, then SMS). The phone
// is the E.164 number; it is the only place that may use it.
type Sender interface {
	Send(ctx context.Context, phone, code, requestID string) error
}

// Config is what the OTP service needs besides its collaborators.
type Config struct {
	Key           []byte // HMAC key for phone hashes and codes, at least 32 bytes
	BudgetPerHour int    // OTPs the whole system may send per hour
	Clock         func() time.Time
	Tunables      func() model.Tunables // the abuse limits, read at every check (required: the config service's, or model.DefaultTunables)
}

// OTP signs shoppers in by a code sent to their phone.
type OTP struct {
	store   OTPStore
	users   Users
	captcha Captcha
	sender  Sender
	cfg     Config
	log     *slog.Logger

	mu         sync.Mutex
	warnedHour time.Time
}

// NewOTP checks cfg and returns the service.
func NewOTP(store OTPStore, users Users, captcha Captcha, sender Sender, cfg Config, log *slog.Logger) (*OTP, error) {
	if len(cfg.Key) < 32 {
		return nil, fmt.Errorf("otp key is %d bytes, want at least 32", len(cfg.Key))
	}
	if cfg.Tunables == nil {
		return nil, errors.New("otp tunables are required")
	}
	if cfg.BudgetPerHour < 1 {
		return nil, fmt.Errorf("otp budget per hour is %d, want at least 1", cfg.BudgetPerHour)
	}
	return &OTP{store: store, users: users, captcha: captcha, sender: sender, cfg: cfg, log: log}, nil
}

var (
	requestIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
	codePattern      = regexp.MustCompile(`^[0-9]{6}$`)
	// anonymousIDPattern is the id a browser or app gave itself (the same shape POST /api/v1/events accepts).
	anonymousIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

// RequestOtp sends a code to phone and returns the id of the request. Order matters: the cheap
// refusals come first, and the IP counts before the captcha so that a flood of bad tokens
// cannot turn this service into a Cloudflare client. Only after both does it read the users table.
//   - ModeSignUp: a registered phone is ErrAccountExists (the sign-up page sends the shopper to log in).
//   - ModeLogin: the password is checked first and only then is a code sent, so nobody can make this
//     service text a phone without its password; an unknown phone, a wrong password and an account
//     without a password are all ErrInvalidCredentials, and cost one argon2 check each.
//   - ModeReset: a code goes to an ACTIVE account only, but the answer is a request id either way.
//
// Sign-up and login use the SIGN_IN purpose: a code only proves the phone, and what it opens is
// decided by the account's existence. A reset code has its own purpose.
func (s *OTP) RequestOtp(ctx context.Context, mode model.AuthMode, phone, password, clientIP, captchaToken string) (string, error) {
	e164, err := model.NormalizePhone(phone)
	if err != nil {
		return "", err
	}
	addr, err := netip.ParseAddr(clientIP)
	if err != nil || captchaToken == "" || len(captchaToken) > model.CaptchaTokenMax ||
		(mode == model.ModeLogin && (password == "" || len(password) > pwd.MaxLen*4 /* bytes */)) {
		return "", model.ErrInvalidArgument
	}
	addr = addr.Unmap()
	allowed, err := s.store.AllowIP(ctx, ipKey(addr), s.cfg.Tunables().IPRequestsPerHour)
	if err != nil {
		return "", s.unavailable(ctx, "ip limit", err)
	}
	if !allowed {
		return "", model.RateLimited{After: time.Hour}
	}
	if err := s.captcha.Verify(ctx, captchaToken, addr.String()); err != nil {
		if errors.Is(err, model.ErrCaptcha) {
			return "", err
		}
		s.log.ErrorContext(ctx, "captcha check failed, refusing", "error", err)
		return "", model.ErrTryLater
	}

	switch mode {
	case model.ModeSignUp:
		_, found, err := s.users.Credentials(ctx, e164)
		if err != nil {
			return "", s.unavailable(ctx, "phone lookup", err)
		}
		if found {
			return "", model.ErrAccountExists
		}
		return s.SendCode(ctx, model.PurposeSignIn, e164)
	case model.ModeLogin:
		if err := s.checkPassword(ctx, e164, password); err != nil {
			return "", err
		}
		return s.SendCode(ctx, model.PurposeSignIn, e164)
	case model.ModeReset:
		c, found, err := s.users.Credentials(ctx, e164)
		if err != nil {
			return "", s.unavailable(ctx, "phone lookup", err)
		}
		if !found || c.Status != "ACTIVE" {
			return randomHex(16) // shortcut: an unknown phone is not throttled like a known one (60 s cooldown), so repeating the request tells them apart; fix with a fake cooldown if it matters
		}
		return s.SendCode(ctx, model.PurposeResetPassword, e164)
	}
	return "", model.ErrInvalidArgument
}

// checkPassword is the first half of a login. Attempts are counted per phone, right or wrong, so a
// password cannot be guessed faster than Tunables.PasswordTriesPerHour an hour (a shopper's own phone being
// locked out by someone else's guesses is the price; the IP limit and the captcha make that costly).
func (s *OTP) checkPassword(ctx context.Context, e164, pw string) error {
	ok, err := s.store.AllowIP(ctx, "pw:"+s.phoneHash(e164), s.cfg.Tunables().PasswordTriesPerHour)
	if err != nil {
		return s.unavailable(ctx, "password attempt limit", err)
	}
	if !ok {
		return model.RateLimited{After: time.Hour}
	}
	c, found, err := s.users.Credentials(ctx, e164)
	if err != nil {
		return s.unavailable(ctx, "phone lookup", err)
	}
	if !found || c.PasswordHash == "" {
		pwd.Spend(pw)
		return model.ErrInvalidCredentials
	}
	if !pwd.Verify(c.PasswordHash, pw) {
		return model.ErrInvalidCredentials
	}
	if c.Status != "ACTIVE" {
		return model.ErrAccountLocked // said only to someone who knows the password
	}
	return nil
}

// SendCode stores a code for phone (E.164) bound to purpose and sends it, after the per-phone
// cooldown and hourly cap and the system-wide hourly budget (the IP limit and the captcha are
// RequestOtp's: a caller of SendCode has its own reason to be trusted). It returns the request id.
func (s *OTP) SendCode(ctx context.Context, purpose, e164 string) (string, error) {
	requestID, err := randomHex(model.RequestIDLen / 2)
	if err != nil {
		return "", err
	}
	code, err := randomCode()
	if err != nil {
		return "", err
	}
	t := s.cfg.Tunables() // one snapshot: the wait reported is the one the store set
	res, err := s.store.Store(ctx, purpose, requestID, s.phoneHash(e164), s.codeHMAC(purpose, requestID, e164, code), t)
	if err != nil {
		return "", s.unavailable(ctx, "store", err)
	}
	switch res {
	case model.Stored:
	case model.CoolingDown:
		return "", model.RateLimited{After: t.Cooldown()}
	default: // model.PhoneCapped
		return "", model.RateLimited{After: time.Hour}
	}
	// The code is stored but not sent when the budget is spent: nobody has its request id.
	if err := s.consumeBudget(ctx); err != nil {
		return "", err
	}
	// A failed send is not refunded: the budget counts attempts, because a provider that fails
	// after accepting the message would otherwise be a free retry loop for an attacker.
	if err := s.sender.Send(ctx, e164, code, requestID); err != nil {
		s.log.ErrorContext(ctx, "otp send failed", "otp_request_id", requestID, "error", err)
		return "", model.ErrTryLater
	}
	return requestID, nil
}

func (s *OTP) consumeBudget(ctx context.Context) error {
	hour := s.cfg.Clock().UTC().Truncate(time.Hour)
	sent, ok, err := s.users.ConsumeBudget(ctx, hour, s.cfg.BudgetPerHour)
	if err != nil {
		return s.unavailable(ctx, "budget", err)
	}
	if !ok {
		s.log.ErrorContext(ctx, "otp hourly budget spent", "budget", s.cfg.BudgetPerHour)
		return model.RateLimited{After: hour.Add(time.Hour).Sub(s.cfg.Clock())}
	}
	if sent*5 >= s.cfg.BudgetPerHour*4 { // 80%
		s.mu.Lock()
		first := !s.warnedHour.Equal(hour)
		s.warnedHour = hour
		s.mu.Unlock()
		if first {
			s.log.WarnContext(ctx, "otp hourly budget at 80%", "sent", sent, "budget", s.cfg.BudgetPerHour)
		}
	}
	return nil
}

// VerifyOtp checks the code of a request and returns the account of phone, creating it on the
// first sign-in. isNew is only ever reported to someone who proved they hold the phone.
// termsVersion is the terms text the shopper accepted by signing in: it must be the current one,
// and it is checked BEFORE the code is consumed (a code is single use: a shopper who was shown an
// old text must be able to reload, read the new one and use the same code). The account and its
// TERMS consent are written together or not at all.
func (s *OTP) VerifyOtp(ctx context.Context, mode model.AuthMode, requestID, phone, code, termsVersion, fullName, password string) (userID string, isNew bool, err error) {
	e164, err := model.NormalizePhone(phone)
	if err != nil || !requestIDPattern.MatchString(requestID) || !codePattern.MatchString(code) {
		return "", false, model.ErrInvalidArgument
	}
	if mode != model.ModeLogin && mode != model.ModeSignUp {
		return "", false, model.ErrInvalidArgument
	}
	if termsVersion != model.PolicyVersion {
		return "", false, model.ErrPolicyOutdated
	}
	// A sign-up's name and password are checked before the code is consumed, like the terms: a shopper
	// who mistyped one can fix it and use the same code.
	var create *model.NewAccount
	if mode == model.ModeSignUp {
		name := strings.TrimSpace(fullName)
		if n := utf8.RuneCountInString(name); n < 1 || n > 100 || !utf8.ValidString(name) {
			return "", false, model.ErrInvalidArgument
		}
		if !pwd.Valid(password) {
			return "", false, model.ErrWeakPassword
		}
		create = &model.NewAccount{FullName: name}
	}
	if err := s.CheckCode(ctx, model.PurposeSignIn, requestID, e164, code); err != nil {
		return "", false, err
	}
	if create != nil {
		if create.PasswordHash, err = pwd.Hash(password); err != nil {
			return "", false, err
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", false, err
	}
	u, created, err := s.users.FindOrCreate(ctx, id.String(), e164, termsVersion, create)
	if err != nil {
		return "", false, err
	}
	if mode == model.ModeSignUp && !created { // the phone was registered while the code was out
		return "", false, model.ErrAccountExists
	}
	if u.Status != "ACTIVE" {
		return "", false, model.ErrAccountLocked
	}
	return u.ID, created, nil
}

// RecordLogin tells the analytics side that userID has just signed in from the client that calls itself anonymousID (user.logged_in,
// the source of the identify event). An id that is not well formed is ignored: a sign-in is never refused for it.
func (s *OTP) RecordLogin(ctx context.Context, userID, anonymousID string) error {
	if !anonymousIDPattern.MatchString(anonymousID) {
		return nil
	}
	return s.users.RecordLogin(ctx, userID, anonymousID, s.cfg.Clock())
}

// ResetPassword sets password as the new one of the account of phone, with a code requested in
// ModeReset, and ends every session of it. The password is checked before the code is consumed.
func (s *OTP) ResetPassword(ctx context.Context, requestID, phone, code, password string) error {
	e164, err := model.NormalizePhone(phone)
	if err != nil || !requestIDPattern.MatchString(requestID) || !codePattern.MatchString(code) {
		return model.ErrInvalidArgument
	}
	if !pwd.Valid(password) {
		return model.ErrWeakPassword
	}
	if err := s.CheckCode(ctx, model.PurposeResetPassword, requestID, e164, code); err != nil {
		return err
	}
	hash, err := pwd.Hash(password)
	if err != nil {
		return err
	}
	if _, err := s.users.SetPassword(ctx, e164, hash, s.cfg.Clock()); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return model.ErrExpired // the account went between the code and now: the code is as good as gone
		}
		return err
	}
	return nil
}

// CheckCode consumes the code of a request: nil when it is the right one for purpose and phone
// (E.164), model.ErrExpired when there is no such request (or it is used up), model.ErrInvalidCode
// otherwise. A code of another purpose is a wrong code, and costs an attempt.
func (s *OTP) CheckCode(ctx context.Context, purpose, requestID, e164, code string) error {
	res, err := s.store.Verify(ctx, requestID, s.phoneHash(e164), s.codeHMAC(purpose, requestID, e164, code), s.cfg.Tunables().MaxAttempts)
	if err != nil {
		return s.unavailable(ctx, "verify", err)
	}
	switch res {
	case model.Verified:
		return nil
	case model.NoRequest:
		return model.ErrExpired
	}
	return model.ErrInvalidCode
}

// unavailable logs a dependency failure (never with the phone) and returns the error to refuse with.
func (s *OTP) unavailable(ctx context.Context, what string, err error) error {
	s.log.ErrorContext(ctx, "otp dependency failed, refusing", "dependency", what, "error", err)
	return model.ErrUnavailable
}

// ipKey counts an IPv6 client by its /64, the block one subscriber gets (as the gateway's rate limit does).
func ipKey(a netip.Addr) string {
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}

// phoneHash is what the store keeps of a phone: keyed, so a dump of the cache cannot be turned
// back into numbers (there are only ~10^8 of them).
func (s *OTP) phoneHash(phone string) string { return s.mac("phone\x00" + phone) }

// codeHMAC binds a code to its purpose, request and phone. The fields cannot contain \x00
// (hex, digits, a constant), so the encoding is unambiguous.
func (s *OTP) codeHMAC(purpose, requestID, phone, code string) string {
	return s.mac("otp\x00" + purpose + "\x00" + requestID + "\x00" + phone + "\x00" + code)
}

func (s *OTP) mac(msg string) string {
	m := hmac.New(sha256.New, s.cfg.Key)
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func randomCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
