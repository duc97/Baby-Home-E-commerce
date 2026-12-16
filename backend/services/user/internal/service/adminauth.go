package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// PasskeyStore is the Postgres side of staff sign-in (repository.Passkeys). Anything about an
// account that is not ACTIVE or holds no role is model.ErrNotFound.
type PasskeyStore interface {
	StaffPhone(ctx context.Context, userID string) (string, error)
	Roles(ctx context.Context, userID string) (roles []string, latestGrant time.Time, err error)
	CloneWarning(ctx context.Context, userID string, credentialID []byte) error
	List(ctx context.Context, userID string) ([]model.Passkey, error)
	Add(ctx context.Context, userID string, p model.Passkey) error
	Login(ctx context.Context, userID string, p model.Passkey) (roles []string, err error)
	StepUp(ctx context.Context, userID string, p model.Passkey) error
}

// KV is the cache calls staff sign-in makes (*cache.Client). Its keys are database-design.html §7.2's
// admin:* ones; losing any of them only ends a ceremony, a code or a session (fail closed).
type KV interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	GetDel(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	SetIfExists(ctx context.Context, key string, val []byte, ttl time.Duration) (bool, error)
	Del(ctx context.Context, keys ...string) error
}

// StaffTokens signs staff access tokens (authn.Issuer made by NewAdminIssuer).
type StaffTokens interface {
	IssueRoles(userID, sid string, roles []string) (token string, expires time.Time, err error)
}

// AdminConfig is the relying party (the RP ID and the origins the admin app is served from) and the abuse limits, which are required.
type AdminConfig struct {
	RPID     string
	Origins  []string
	Tunables func() model.Tunables
}

// AdminAuth signs staff in with a passkey (B4.6b). A passkey with user verification is two factors
// and cannot be phished, so there is no OTP at sign-in; the OTP is at enrollment, where the
// account's own phone vouches for whoever holds the operator's one-time code.
type AdminAuth struct {
	store  PasskeyStore
	kv     KV
	codes  Codes
	tokens StaffTokens
	wa     *webauthn.WebAuthn
	clock  func() time.Time
	log    *slog.Logger
	tun    func() model.Tunables
}

// NewAdminAuth checks the relying party configuration.
func NewAdminAuth(store PasskeyStore, kv KV, codes Codes, tokens StaffTokens, cfg AdminConfig, clock func() time.Time, log *slog.Logger) (*AdminAuth, error) {
	if cfg.Tunables == nil {
		return nil, errors.New("admin tunables are required")
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID: cfg.RPID, RPDisplayName: "Nhà Bé admin", RPOrigins: cfg.Origins,
		AttestationPreference: protocol.PreferNoAttestation,
		// Required, not preferred: assertions are checked for the UV flag, and a passkey that cannot be found by the browser is no use here.
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(), UserVerification: protocol.VerificationRequired},
	})
	if err != nil {
		return nil, fmt.Errorf("webauthn: %w", err)
	}
	return &AdminAuth{store: store, kv: kv, codes: codes, tokens: tokens, wa: wa, clock: clock, log: log, tun: cfg.Tunables}, nil
}

var enrollCodePattern = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func sum(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(h[:])
}

func enrollKey(code string) string { return "admin:enroll:" + sum(strings.ToUpper(code)) }

// NewEnrollCode stores a one-time code (128 bits, valid 15 minutes) that lets the staff account
// userID enroll a passkey, and returns it. The operator's command line calls it (B4.6b).
func NewEnrollCode(ctx context.Context, kv KV, userID string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	return code, kv.Set(ctx, enrollKey(code), []byte(userID), model.EnrollCodeTTL)
}

// EndSessions ends every session userID has so far, at once: the operator's -revoke-role calls it, so a revoked account does not
// wait for its next refresh.
func EndSessions(ctx context.Context, kv KV, userID string) error {
	return endSessions(ctx, kv, userID, time.Now())
}

// ceremony is what a begun registration or login keeps in the cache until its single finish.
type ceremony struct {
	Kind       string `json:"kind"` // "register" or "login"
	UserID     string `json:"user_id,omitempty"`
	CodeKey    string `json:"code_key,omitempty"`    // the enrollment code, consumed by a successful register
	OTPRequest string `json:"otp_request,omitempty"` // the enrollment OTP
	Session    webauthn.SessionData
}

// staffUser is the WebAuthn view of an account: its id is the user handle (16 bytes), its names are
// neutral because passkey managers sync them to the person's other devices.
type staffUser struct {
	id    uuid.UUID
	creds []webauthn.Credential
}

func (u staffUser) WebAuthnID() []byte { return u.id[:] }
func (u staffUser) WebAuthnName() string {
	return "nhabe-admin-" + hex.EncodeToString(u.id[12:]) // the random end of a UUIDv7, not the timestamp
}
func (u staffUser) WebAuthnDisplayName() string                { return u.WebAuthnName() }
func (u staffUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (a *AdminAuth) user(ctx context.Context, userID string) (staffUser, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return staffUser{}, err
	}
	ps, err := a.store.List(ctx, userID)
	u := staffUser{id: id}
	for _, p := range ps {
		f := protocol.FlagUserPresent | protocol.FlagUserVerified
		if p.BackupEligible {
			f |= protocol.FlagBackupEligible
		}
		if p.BackupState {
			f |= protocol.FlagBackupState
		}
		u.creds = append(u.creds, webauthn.Credential{ID: p.CredentialID, PublicKey: p.PublicKey, Flags: webauthn.NewCredentialFlags(f),
			Authenticator: webauthn.Authenticator{SignCount: p.SignCount}})
	}
	return u, err
}

// deny logs why a ceremony was refused (never what the client sent) and returns the one answer clients get.
func (a *AdminAuth) deny(ctx context.Context, what string, err error) error {
	var limited model.RateLimited
	switch {
	case errors.Is(err, model.ErrUnavailable), errors.As(err, &limited):
		return err
	case err != nil:
		// The class and a short prefix only: library errors can quote what the client sent.
		a.log.InfoContext(ctx, "admin auth refused", "step", what, "error_type", fmt.Sprintf("%T", err), "error", truncate(err.Error(), 100))
	default:
		a.log.InfoContext(ctx, "admin auth refused", "step", what)
	}
	return model.ErrAdminAuth
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// down logs a failed cache call and answers that the service is unavailable.
func (a *AdminAuth) down(ctx context.Context, what string, err error) error {
	a.log.ErrorContext(ctx, "admin cache failed, refusing", "step", what, "error", err)
	return model.ErrUnavailable
}

func (a *AdminAuth) begin(ctx context.Context, c ceremony) (id string, err error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id = hex.EncodeToString(b)
	raw, _ := json.Marshal(c)
	if err := a.kv.Set(ctx, "admin:ceremony:"+id, raw, model.CeremonyTTL); err != nil {
		return "", a.down(ctx, "store ceremony", err)
	}
	return id, nil
}

// take consumes a ceremony: GETDEL, so of two finishes with the same id only one gets it, and a
// failed finish is over (the challenge is never offered twice).
func (a *AdminAuth) take(ctx context.Context, id, kind string) (c ceremony, err error) {
	raw, ok, err := a.kv.GetDel(ctx, "admin:ceremony:"+id)
	if err != nil {
		return c, a.down(ctx, "take ceremony", err)
	}
	if !ok || json.Unmarshal(raw, &c) != nil || c.Kind != kind {
		return c, a.deny(ctx, "ceremony", nil)
	}
	return c, nil
}

// BeginRegistration starts the enrollment of a passkey for the owner of the code: it sends an OTP
// to that account's own phone (the request names none) and returns the ceremony id and the
// WebAuthn creation options (JSON) for the browser. The code is not consumed: a cancelled
// ceremony can be started again until the code expires.
func (a *AdminAuth) BeginRegistration(ctx context.Context, code string) (string, []byte, error) {
	code = strings.ToUpper(code)
	if !enrollCodePattern.MatchString(code) {
		return "", nil, a.deny(ctx, "code format", nil)
	}
	uid, ok, err := a.kv.Get(ctx, enrollKey(code))
	if err != nil {
		return "", nil, a.down(ctx, "read code", err)
	}
	if !ok {
		return "", nil, a.deny(ctx, "unknown code", nil)
	}
	phone, err := a.store.StaffPhone(ctx, string(uid))
	if err != nil {
		return "", nil, a.deny(ctx, "staff account", err)
	}
	u, err := a.user(ctx, string(uid))
	if err != nil {
		return "", nil, err
	}
	var excluded []protocol.CredentialDescriptor // the browser refuses an authenticator that is enrolled already, before the code is spent
	for _, c := range u.creds {
		excluded = append(excluded, c.Descriptor())
	}
	creation, session, err := a.wa.BeginRegistration(u, webauthn.WithExclusions(excluded))
	if err != nil {
		return "", nil, err
	}
	otp, err := a.codes.SendCode(ctx, model.PurposeEnrollPasskey, phone)
	if err != nil {
		return "", nil, a.deny(ctx, "send otp", err)
	}
	id, err := a.begin(ctx, ceremony{Kind: "register", UserID: string(uid), CodeKey: enrollKey(code), OTPRequest: otp, Session: *session})
	if err != nil {
		return "", nil, err
	}
	opts, err := json.Marshal(creation)
	return id, opts, err
}

// FinishRegistration stores the passkey when the OTP is right and the browser's response is a valid,
// user-verified registration. The enrollment code is consumed last, so a mistake costs only the ceremony.
func (a *AdminAuth) FinishRegistration(ctx context.Context, ceremonyID, otp string, credential []byte) error {
	c, err := a.take(ctx, ceremonyID, "register")
	if err != nil {
		return err
	}
	phone, err := a.store.StaffPhone(ctx, c.UserID)
	if err != nil {
		return a.deny(ctx, "staff account", err)
	}
	if !requestIDPattern.MatchString(c.OTPRequest) || !codePattern.MatchString(otp) {
		return a.deny(ctx, "otp format", nil)
	}
	if err := a.codes.CheckCode(ctx, model.PurposeEnrollPasskey, c.OTPRequest, phone, otp); err != nil {
		return a.deny(ctx, "otp", err)
	}
	u, err := a.user(ctx, c.UserID)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return a.deny(ctx, "parse registration", err)
	}
	cred, err := a.wa.CreateCredential(u, c.Session, parsed)
	if err != nil {
		return a.deny(ctx, "verify registration", err)
	}
	if _, ok, err := a.kv.GetDel(ctx, c.CodeKey); err != nil {
		return a.down(ctx, "consume code", err)
	} else if !ok {
		return a.deny(ctx, "code used or expired", nil)
	}
	err = a.store.Add(ctx, c.UserID, model.Passkey{CredentialID: cred.ID, PublicKey: cred.PublicKey, SignCount: cred.Authenticator.SignCount,
		BackupEligible: cred.Flags.BackupEligible, BackupState: cred.Flags.BackupState})
	if errors.Is(err, model.ErrNotFound) || errors.Is(err, model.ErrExists) {
		return a.deny(ctx, "staff account or duplicate passkey", err)
	}
	return err
}

// BeginLogin starts a sign-in with a discoverable passkey: no account is named, the passkey says whose it is.
func (a *AdminAuth) BeginLogin(ctx context.Context) (string, []byte, error) {
	assertion, session, err := a.wa.BeginDiscoverableLogin()
	if err != nil {
		return "", nil, err
	}
	id, err := a.begin(ctx, ceremony{Kind: "login", Session: *session})
	if err != nil {
		return "", nil, err
	}
	opts, err := json.Marshal(assertion)
	return id, opts, err
}

// AdminSession is what a successful sign-in or refresh gives the gateway.
type AdminSession struct {
	AccessToken    string
	AccessExpires  time.Time
	Session        string // the session token; empty on a refresh (it does not change)
	SessionExpires time.Time
	Roles          []string
}

type sessionState struct {
	UserID  string    `json:"user_id"`
	Created time.Time `json:"created"`
}

// FinishLogin verifies the assertion (user verification required, a counter that went backwards or
// a clone warning refused), checks in Postgres that the account is ACTIVE and still holds a role,
// and opens the session.
func (a *AdminAuth) FinishLogin(ctx context.Context, ceremonyID string, credential []byte) (AdminSession, error) {
	c, err := a.take(ctx, ceremonyID, "login")
	if err != nil {
		return AdminSession{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(credential)
	if err != nil {
		return AdminSession{}, a.deny(ctx, "parse assertion", err)
	}
	var lookupErr error // a database failure is not a bad assertion
	user, cred, err := a.wa.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		id, err := uuid.FromBytes(handle) // exactly 16 bytes, or an error
		if err != nil {
			return nil, err
		}
		u, err := a.user(ctx, id.String())
		if err != nil {
			lookupErr = err
			a.log.ErrorContext(ctx, "passkey lookup failed", "error", err)
		}
		return u, err
	}, c.Session, parsed)
	if lookupErr != nil {
		return AdminSession{}, model.ErrUnavailable
	}
	if err != nil {
		return AdminSession{}, a.deny(ctx, "verify assertion", err)
	}
	uid := uuid.UUID(user.WebAuthnID()).String()
	if cred.Authenticator.CloneWarning {
		a.log.WarnContext(ctx, "passkey sign count went backwards, refused: possible clone", "user_id", uid)
		if err := a.store.CloneWarning(ctx, uid, cred.ID); err != nil {
			a.log.ErrorContext(ctx, "clone warning not audited", "error", err)
		}
		return AdminSession{}, model.ErrAdminAuth
	}
	roles, err := a.store.Login(ctx, uid, model.Passkey{CredentialID: cred.ID, SignCount: cred.Authenticator.SignCount, BackupState: cred.Flags.BackupState})
	if errors.Is(err, model.ErrNotFound) {
		return AdminSession{}, a.deny(ctx, "staff account", err)
	} else if err != nil {
		return AdminSession{}, err
	}
	return a.open(ctx, uid, roles)
}

// open starts a session for userID: a random token (the cache keeps its hash, which is also the
// sid of the access token) idle for 30 minutes, 8 hours at most.
func (a *AdminAuth) open(ctx context.Context, userID string, roles []string) (AdminSession, error) {
	token, _, err := newToken()
	if err != nil {
		return AdminSession{}, err
	}
	now := a.clock()
	raw, _ := json.Marshal(sessionState{UserID: userID, Created: now})
	if err := a.kv.Set(ctx, sessionKey(token), raw, model.AdminSessionIdle); err != nil {
		return AdminSession{}, a.down(ctx, "store session", err)
	}
	s, err := a.access(userID, sum(token), roles)
	s.Session, s.SessionExpires = token, now.Add(model.AdminSessionIdle)
	return s, err
}

func (a *AdminAuth) access(userID, sid string, roles []string) (AdminSession, error) {
	tok, exp, err := a.tokens.IssueRoles(userID, sid, roles)
	return AdminSession{AccessToken: tok, AccessExpires: exp, Roles: roles}, err
}

func sessionKey(token string) string { return "admin:session:" + sum(token) }

// A person's sessions all end by writing one epoch (the time they were ended): a session that began at or before it is dead
// (P5). The epoch outlives every session it can still affect.
func epochKey(userID string) string { return "admin:epoch:" + userID }

func endSessions(ctx context.Context, kv KV, userID string, now time.Time) error {
	return kv.Set(ctx, epochKey(userID), []byte(strconv.FormatInt(now.UnixNano(), 10)), model.AdminSessionMax)
}

// readSession is the session under key; ok is false when it is gone, unreadable, or ended by endSessions.
func readSession(ctx context.Context, kv KV, key string) (raw []byte, st sessionState, ok bool, err error) {
	if raw, ok, err = kv.Get(ctx, key); err != nil || !ok || json.Unmarshal(raw, &st) != nil {
		return nil, st, false, err
	}
	e, _, err := kv.Get(ctx, epochKey(st.UserID))
	if n, _ := strconv.ParseInt(string(e), 10, 64); err == nil && st.Created.UnixNano() <= n {
		return nil, st, false, nil
	}
	return raw, st, err == nil, err
}

// Refresh renews a session and returns a new access token. Postgres is asked again whether the
// account is ACTIVE and holds a role, so a revoked role ends the session here: within one token
// lifetime (5 minutes, plus the verifiers' leeway) of the revocation.
func (a *AdminAuth) Refresh(ctx context.Context, token string) (AdminSession, error) {
	if !refreshPattern.MatchString(token) {
		return AdminSession{}, a.deny(ctx, "session format", nil)
	}
	key := sessionKey(token)
	raw, st, ok, err := readSession(ctx, a.kv, key)
	if err != nil {
		return AdminSession{}, a.down(ctx, "read session", err)
	}
	if !ok {
		return AdminSession{}, a.deny(ctx, "unknown session", nil)
	}
	now := a.clock()
	left := st.Created.Add(model.AdminSessionMax).Sub(now)
	if left <= 0 {
		_ = a.kv.Del(ctx, key)
		return AdminSession{}, a.deny(ctx, "session too old", nil)
	}
	roles, latestGrant, err := a.store.Roles(ctx, st.UserID)
	if err == nil && latestGrant.After(st.Created) { // roles granted since this sign-in: a new grant needs a new passkey login
		err = model.ErrNotFound
	}
	if errors.Is(err, model.ErrNotFound) {
		_ = a.kv.Del(ctx, key)
		return AdminSession{}, a.deny(ctx, "staff account", err)
	} else if err != nil {
		return AdminSession{}, err
	}
	idle := min(model.AdminSessionIdle, left)
	// Only while the session is still there: a Logout that landed since the read above must stay a logout.
	if renewed, err := a.kv.SetIfExists(ctx, key, raw, idle); err != nil {
		return AdminSession{}, a.down(ctx, "renew session", err)
	} else if !renewed {
		return AdminSession{}, a.deny(ctx, "session ended meanwhile", nil)
	}
	s, err := a.access(st.UserID, sum(token), roles)
	s.SessionExpires = now.Add(idle)
	return s, err
}

// Logout ends a session. A token that is not one, or unknown, succeeds.
func (a *AdminAuth) Logout(ctx context.Context, token string) error {
	if !refreshPattern.MatchString(token) {
		return nil
	}
	if err := a.kv.Del(ctx, sessionKey(token)); err != nil {
		return a.down(ctx, "end session", err)
	}
	return nil
}
