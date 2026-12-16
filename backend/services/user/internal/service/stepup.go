package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// Step-up (docs/admin-security-plan.html P2): a dangerous staff write needs one fresh passkey signature, bound to the
// exact request (method, path, sha256 of the body bytes) it authorizes. Begin and Finish are the signature; Consume,
// called by the gateway as the request arrives, spends it. All three act for the X-Staff-Token's admin and its live session.

// stepUp is what a begun step-up keeps in the cache until it is spent: Verified flips at Finish.
type stepUp struct {
	UserID   string `json:"user_id"`
	Sid      string `json:"sid"`
	Binding  string `json:"binding"`
	Verified bool   `json:"verified"`
	Session  webauthn.SessionData
}

var (
	bodyHashPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	stepPathPattern = regexp.MustCompile(`^/admin/api/[\x21-\x7e]{1,230}$`)
)

func stepKey(id string) string { return "admin:stepup:" + id }

func stepBinding(method, path, bodyHash string) string {
	return sum(method, "\n", path, "\n", bodyHash)
}

// live is nil while sid is the live session of userID.
func (a *AdminAuth) live(ctx context.Context, userID, sid string) error {
	_, st, ok, err := readSession(ctx, a.kv, "admin:session:"+sid)
	if err != nil {
		return a.down(ctx, "read session", err)
	}
	if !ok || st.UserID != userID {
		return model.ErrUnauthenticated
	}
	return nil
}

func (a *AdminAuth) saveStepUp(ctx context.Context, id string, s stepUp) error {
	raw, _ := json.Marshal(s)
	if err := a.kv.Set(ctx, stepKey(id), raw, model.StepUpTTL); err != nil {
		return a.down(ctx, "store step-up", err)
	}
	return nil
}

// BeginStepUp returns the id and the browser's request options (only this admin's passkeys, user verification required).
func (a *AdminAuth) BeginStepUp(ctx context.Context, userID, sid, method, path, bodyHash string) (string, []byte, error) {
	if (method != "POST" && method != "PATCH") || !stepPathPattern.MatchString(path) || !bodyHashPattern.MatchString(bodyHash) {
		return "", nil, model.ErrInvalidArgument
	}
	if err := a.live(ctx, userID, sid); err != nil {
		return "", nil, err
	}
	u, err := a.user(ctx, userID)
	if err != nil || len(u.creds) == 0 {
		return "", nil, a.deny(ctx, "step-up account", err)
	}
	assertion, session, err := a.wa.BeginLogin(u)
	if err != nil {
		return "", nil, err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	id := hex.EncodeToString(b)
	if err := a.saveStepUp(ctx, id, stepUp{UserID: userID, Sid: sid, Binding: stepBinding(method, path, bodyHash), Session: *session}); err != nil {
		return "", nil, err
	}
	opts, err := json.Marshal(assertion)
	return id, opts, err
}

// takeStepUp spends the record: GETDEL, so of two calls with one id only one gets it. A record that is not this
// admin's session's, or is not in the wanted state, is refused (and gone).
func (a *AdminAuth) takeStepUp(ctx context.Context, userID, sid, id string, verified bool) (s stepUp, err error) {
	raw, ok, err := a.kv.GetDel(ctx, stepKey(id))
	if err != nil {
		return s, a.down(ctx, "take step-up", err)
	}
	if !ok || json.Unmarshal(raw, &s) != nil || s.UserID != userID || s.Sid != sid || s.Verified != verified {
		return s, model.ErrStepUp
	}
	return s, nil
}

func strikesKey(sid string) string { return "admin:stepup-strikes:" + sid }

// strike counts a wrong signature; the fifth in a row ends all the person's sessions. Not atomic: a race can only let one extra try through.
func (a *AdminAuth) strike(ctx context.Context, userID, sid string) {
	raw, _, _ := a.kv.Get(ctx, strikesKey(sid))
	n, _ := strconv.Atoi(string(raw))
	n++
	telemetry.Count(ctx, "admin_stepup_total", "result", "bad_signature")
	if n >= a.tun().StepUpStrikes {
		a.log.WarnContext(ctx, "step-up signature refused too often, session ended", "sid", sid)
		_ = endSessions(ctx, a.kv, userID, a.clock())
		_ = a.kv.Del(ctx, strikesKey(sid))
		return
	}
	_ = a.kv.Set(ctx, strikesKey(sid), []byte(strconv.Itoa(n)), model.AdminSessionIdle)
}

// FinishStepUp verifies the assertion and leaves the step-up verified for consuming.
func (a *AdminAuth) FinishStepUp(ctx context.Context, userID, sid, id string, credential []byte) error {
	if err := a.live(ctx, userID, sid); err != nil {
		return err
	}
	s, err := a.takeStepUp(ctx, userID, sid, id, false)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(credential)
	if err != nil {
		a.strike(ctx, userID, sid)
		return a.deny(ctx, "parse step-up", err)
	}
	u, err := a.user(ctx, userID)
	if err != nil {
		return err
	}
	cred, err := a.wa.ValidateLogin(u, s.Session, parsed)
	if err != nil {
		a.strike(ctx, userID, sid)
		return a.deny(ctx, "verify step-up", err)
	}
	if cred.Authenticator.CloneWarning {
		a.log.WarnContext(ctx, "passkey sign count went backwards, refused: possible clone", "user_id", userID)
		if err := a.store.CloneWarning(ctx, userID, cred.ID); err != nil {
			a.log.ErrorContext(ctx, "clone warning not audited", "error", err)
		}
		return model.ErrAdminAuth
	}
	if err := a.store.StepUp(ctx, userID, model.Passkey{CredentialID: cred.ID, SignCount: cred.Authenticator.SignCount, BackupState: cred.Flags.BackupState}); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return a.deny(ctx, "staff account", err)
		}
		return err
	}
	_ = a.kv.Del(ctx, strikesKey(sid))
	s.Verified = true
	return a.saveStepUp(ctx, id, s)
}

// ConsumeStepUp spends the step-up id for the request described by method, path and bodyHash.
func (a *AdminAuth) ConsumeStepUp(ctx context.Context, userID, sid, id, method, path, bodyHash string) error {
	if err := a.live(ctx, userID, sid); err != nil {
		return err
	}
	s, err := a.takeStepUp(ctx, userID, sid, id, true)
	if err != nil {
		return err
	}
	if s.Binding != stepBinding(method, path, bodyHash) {
		return model.ErrStepUp
	}
	return nil
}
