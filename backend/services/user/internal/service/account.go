package service

import (
	"context"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// AccountStore is the Postgres side of account deletion and export (repository.Account). Every
// call takes the caller's user id and sid (the session) from the verified token, and answers
// model.ErrUnauthenticated unless the user is ACTIVE and the session is not revoked.
type AccountStore interface {
	// Guard returns the caller's own phone, or model.ErrRoleHeld while they hold a role.
	Guard(ctx context.Context, userID, sid string) (phone string, err error)
	Delete(ctx context.Context, userID, sid string) error
	Export(ctx context.Context, userID, sid string) (model.Export, error)
}

// Codes sends and checks OTPs bound to a purpose (*OTP).
type Codes interface {
	SendCode(ctx context.Context, purpose, e164 string) (requestID string, err error)
	CheckCode(ctx context.Context, purpose, requestID, e164, code string) error
}

// Account deletes an account after the shopper proves, again, that they hold the phone.
type Account struct {
	store AccountStore
	codes Codes
	clock func() time.Time
}

// NewAccount returns the service.
func NewAccount(store AccountStore, codes Codes, clock func() time.Time) *Account {
	return &Account{store: store, codes: codes, clock: clock}
}

// RequestDeletionOtp sends a code to the caller's own phone. The checks come first, so nothing is
// sent (or counted against the limits) for a caller who could not delete the account anyway.
func (a *Account) RequestDeletionOtp(ctx context.Context, userID, sid string) (string, error) {
	phone, err := a.store.Guard(ctx, userID, sid)
	if err != nil {
		return "", err
	}
	return a.codes.SendCode(ctx, model.PurposeDeleteAccount, phone)
}

// Delete deletes the account when the code of requestID is right. The role and session checks run
// BEFORE the code is consumed (a code is single use: someone told to revoke a role first keeps it),
// and again inside the deleting transaction.
func (a *Account) Delete(ctx context.Context, userID, sid, requestID, code string) error {
	if !requestIDPattern.MatchString(requestID) || !codePattern.MatchString(code) {
		return model.ErrInvalidArgument
	}
	phone, err := a.store.Guard(ctx, userID, sid)
	if err != nil {
		return err
	}
	if err := a.codes.CheckCode(ctx, model.PurposeDeleteAccount, requestID, phone, code); err != nil {
		return err
	}
	return a.store.Delete(ctx, userID, sid)
}

// Export returns what is held about the caller, with every notification topic present.
func (a *Account) Export(ctx context.Context, userID, sid string) (model.Export, error) {
	e, err := a.store.Export(ctx, userID, sid)
	if err != nil {
		return model.Export{}, err
	}
	e.ExportedAt, e.Prefs = a.clock(), withDefaults(e.Prefs)
	return e, nil
}
