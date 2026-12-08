package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// StaffStore is the Postgres side of staff management (repository.Roles). Each method checks that
// the actor is an ADMIN in Postgres, now.
type StaffStore interface {
	GrantBy(ctx context.Context, actor uuid.UUID, phone, role string) (userID string, err error)
	RevokeBy(ctx context.Context, actor uuid.UUID, userID, role string) error
	RequestBy(ctx context.Context, actor uuid.UUID, action, userID, role string) (string, error)
	ListPendingBy(ctx context.Context, actor uuid.UUID) ([]model.PendingAction, error)
	ApproveBy(ctx context.Context, actor uuid.UUID, id string) (model.PendingAction, error)
	RejectBy(ctx context.Context, actor uuid.UUID, id string) error
	ListStaff(ctx context.Context, actor uuid.UUID) ([]model.StaffMember, error)
	RevealBy(ctx context.Context, actor uuid.UUID, userID string) (model.StaffMember, error)
	PasskeysOf(ctx context.Context, actor uuid.UUID) ([]model.PasskeyInfo, error)
	RevokePasskeyBy(ctx context.Context, actor uuid.UUID, id string) error
	HoldsRoles(ctx context.Context, actor uuid.UUID, roles []string) error
	ActiveUsersByPhone(ctx context.Context, actor uuid.UUID, phones []string) (map[string]string, error)
}

// Staff is the admin's staff management (B4.6c). The actor is the staff token's account (the handler
// takes it from the verified X-Staff-Token, never from a message) and its session must be live in
// the cache: logging out, or the 30 idle minutes, ends it at once, where the token would live on.
type Staff struct {
	store StaffStore
	kv    KV
	clock func() time.Time
}

// NewStaff returns the service.
func NewStaff(store StaffStore, kv KV, clock func() time.Time) *Staff {
	return &Staff{store: store, kv: kv, clock: clock}
}

// actor is the account behind userID and its live session sid.
func (s *Staff) actor(ctx context.Context, userID, sid string) (uuid.UUID, error) {
	id, err := uuid.Parse(userID)
	if err != nil || sid == "" {
		return uuid.Nil, model.ErrUnauthenticated
	}
	_, st, ok, err := readSession(ctx, s.kv, "admin:session:"+sid) // sid is the hash sessionKey puts in the key
	if err != nil {
		return uuid.Nil, model.ErrUnavailable
	}
	if !ok || st.UserID != userID {
		return uuid.Nil, model.ErrUnauthenticated
	}
	return id, nil
}

// Authorize is nil when the staff token's account still holds every role the token carries and its
// session is live: what other services' admin calls rely on, so a revoked role or a logout counts
// at once, not when the token expires.
func (s *Staff) Authorize(ctx context.Context, userID, sid string, roles []string) error {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return err
	}
	return s.store.HoldsRoles(ctx, actor, roles)
}

// MaxResolve is how many phones one ResolveCustomers takes.
const MaxResolve = 500

// ResolveCustomers returns the ids of the ACTIVE accounts that have the phones (a number in any accepted form) and the
// phones, as sent, that match none. It takes no fresh sign-in: it changes nothing.
func (s *Staff) ResolveCustomers(ctx context.Context, userID, sid string, phones []string) (ids, unmatched []string, err error) {
	if len(phones) < 1 || len(phones) > MaxResolve {
		return nil, nil, model.ErrInvalidArgument
	}
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return nil, nil, err
	}
	normal := make([]string, 0, len(phones))
	for _, p := range phones {
		if e164, err := model.NormalizePhone(p); err == nil {
			normal = append(normal, e164)
		} else {
			normal = append(normal, "") // no number: never matches
		}
	}
	found, err := s.store.ActiveUsersByPhone(ctx, actor, normal)
	if err != nil {
		return nil, nil, err
	}
	for i, p := range phones {
		if id, ok := found[normal[i]]; ok {
			ids = append(ids, id)
		} else {
			unmatched = append(unmatched, p)
		}
	}
	return ids, unmatched, nil
}

// List returns the staff with masked phones and no names: only an ADMIN gets here (s.actor), and the full contact
// is read one member at a time by Reveal, which is audited.
func (s *Staff) List(ctx context.Context, userID, sid string) ([]model.StaffMember, error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return nil, err
	}
	out, err := s.store.ListStaff(ctx, actor)
	for i := range out {
		out[i].MaskedPhone, out[i].Phone, out[i].FullName = MaskPhone(out[i].Phone), "", ""
	}
	return out, err
}

// Reveal returns the phone and name of the staff member target, as an audited read.
func (s *Staff) Reveal(ctx context.Context, userID, sid, target string) (model.StaffMember, error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return model.StaffMember{}, err
	}
	if _, err := uuid.Parse(target); err != nil {
		return model.StaffMember{}, model.ErrInvalidArgument
	}
	return s.store.RevealBy(ctx, actor, target)
}

// Grant gives the ACTIVE account of phone the role and answers its id. Granting ADMIN only files a request for a second
// ADMIN (P3a) and answers its id instead.
func (s *Staff) Grant(ctx context.Context, userID, sid, phone, role string) (userOrPending string, pending bool, err error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return "", false, err
	}
	e164, err := model.NormalizePhone(phone)
	if err != nil || !model.ValidRole(role) {
		return "", false, model.ErrInvalidArgument
	}
	if role != "ADMIN" {
		id, err := s.store.GrantBy(ctx, actor, e164, role)
		return id, false, err
	}
	found, err := s.store.ActiveUsersByPhone(ctx, actor, []string{e164})
	if err != nil {
		return "", false, err
	}
	target, ok := found[e164]
	if !ok {
		return "", false, model.ErrNotFound
	}
	id, err := s.store.RequestBy(ctx, actor, "role.grant", target, role)
	return id, true, err
}

// Revoke takes the role from the account target; revoking ADMIN only files a request (pending id, else "").
func (s *Staff) Revoke(ctx context.Context, userID, sid, target, role string) (string, error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return "", err
	}
	if _, err := uuid.Parse(target); err != nil || !model.ValidRole(role) {
		return "", model.ErrInvalidArgument
	}
	if role != "ADMIN" {
		return "", s.endAfter(ctx, target, s.store.RevokeBy(ctx, actor, target, role))
	}
	return s.store.RequestBy(ctx, actor, "role.revoke", target, role)
}

// EnrollCode files a request for a passkey enrollment code for the staff account target; the code comes with the approval.
func (s *Staff) EnrollCode(ctx context.Context, userID, sid, target string) (string, error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return "", err
	}
	if _, err := uuid.Parse(target); err != nil {
		return "", model.ErrInvalidArgument
	}
	return s.store.RequestBy(ctx, actor, "passkey.enroll_code", target, "")
}

// Approvals lists the requests that wait for a decision.
func (s *Staff) Approvals(ctx context.Context, userID, sid string) ([]model.PendingAction, error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return nil, err
	}
	return s.store.ListPendingBy(ctx, actor)
}

// Approve runs request id as an ADMIN other than the requester. For an enrollment code it stores the code after the
// audit row committed (a failed store leaves a row for a code nobody has) and returns it with its expiry.
func (s *Staff) Approve(ctx context.Context, userID, sid, id string) (code string, expires time.Time, err error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return "", time.Time{}, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", time.Time{}, model.ErrInvalidArgument
	}
	p, err := s.store.ApproveBy(ctx, actor, id)
	if p.Action == "role.revoke" {
		err = s.endAfter(ctx, p.TargetUser, err)
	}
	if err != nil || p.Action != "passkey.enroll_code" {
		return "", time.Time{}, err
	}
	if code, err = NewEnrollCode(ctx, s.kv, p.TargetUser); err != nil {
		return "", time.Time{}, model.ErrUnavailable
	}
	return code, s.clock().Add(model.EnrollCodeTTL), nil
}

// Reject closes request id without running it.
func (s *Staff) Reject(ctx context.Context, userID, sid, id string) error {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return model.ErrInvalidArgument
	}
	return s.store.RejectBy(ctx, actor, id)
}

// Passkeys lists the caller's own passkeys; any account with a live session may (the owner sees nothing of anyone else's).
func (s *Staff) Passkeys(ctx context.Context, userID, sid string) ([]model.PasskeyInfo, error) {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return nil, err
	}
	return s.store.PasskeysOf(ctx, actor)
}

// RevokePasskey deletes the caller's own passkey id, never the last one.
func (s *Staff) RevokePasskey(ctx context.Context, userID, sid, id string) error {
	actor, err := s.actor(ctx, userID, sid)
	if err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return model.ErrInvalidArgument
	}
	return s.endAfter(ctx, userID, s.store.RevokePasskeyBy(ctx, actor, id))
}

// LogoutAll ends every session of the caller, this one included.
func (s *Staff) LogoutAll(ctx context.Context, userID, sid string) error {
	if _, err := s.actor(ctx, userID, sid); err != nil {
		return err
	}
	return s.end(ctx, userID)
}

func (s *Staff) end(ctx context.Context, userID string) error {
	if endSessions(ctx, s.kv, userID, s.clock()) != nil {
		return model.ErrUnavailable
	}
	return nil
}

// endAfter ends the person's sessions once the change that took away a role or a key (err == nil) is committed (P5).
func (s *Staff) endAfter(ctx context.Context, userID string, err error) error {
	if err != nil {
		return err
	}
	return s.end(ctx, userID)
}
