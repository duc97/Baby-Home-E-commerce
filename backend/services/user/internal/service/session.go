package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// RefreshStore is the refresh_tokens side (repository.Refresh).
type RefreshStore interface {
	Create(ctx context.Context, userID, familyID, tokenID string, hash []byte, expires time.Time) error
	Rotate(ctx context.Context, hash []byte, now time.Time, nextID string, nextHash []byte) (userID, familyID string, expires time.Time, err error)
	Revoke(ctx context.Context, hash []byte, now time.Time) error
	DeleteExpired(ctx context.Context, batch int) (deleted int, locked bool, err error)
}

// Sessions issues, rotates and revokes refresh tokens. A token is 32 random bytes, 43 base64url
// characters; only its SHA-256 is stored (the token has the entropy of a key, so no slow hash).
type Sessions struct {
	store RefreshStore
	clock func() time.Time
	log   *slog.Logger
}

// NewSessions returns the service.
func NewSessions(store RefreshStore, clock func() time.Time, log *slog.Logger) *Sessions {
	return &Sessions{store: store, clock: clock, log: log}
}

var refreshPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// newToken returns a token and the hash that is stored for it.
func newToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

func hashToken(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

// Start opens a session for userID: a new family (its id is the session id, sid) and its first token.
func (s *Sessions) Start(ctx context.Context, userID string) (token, familyID string, expires time.Time, err error) {
	family, err := uuid.NewV7() // its timestamp is the sign-in time that caps the family
	if err != nil {
		return "", "", time.Time{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", "", time.Time{}, err
	}
	token, hash, err := newToken()
	if err != nil {
		return "", "", time.Time{}, err
	}
	expires = model.RefreshExpiry(family.String(), s.clock())
	if err := s.store.Create(ctx, userID, family.String(), id.String(), hash, expires); err != nil {
		return "", "", time.Time{}, err
	}
	return token, family.String(), expires, nil
}

// Refresh trades token for the next one in its family (familyID is the session id). Every refusal is model.ErrInvalidToken.
func (s *Sessions) Refresh(ctx context.Context, token string) (userID, familyID, next string, expires time.Time, err error) {
	if !refreshPattern.MatchString(token) { // no database call for what cannot be a token
		return "", "", "", time.Time{}, model.ErrInvalidToken
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", "", "", time.Time{}, err
	}
	next, nextHash, err := newToken()
	if err != nil {
		return "", "", "", time.Time{}, err
	}
	userID, familyID, expires, err = s.store.Rotate(ctx, hashToken(token), s.clock(), id.String(), nextHash)
	var reuse *model.ReuseError
	if errors.As(err, &reuse) {
		// No user, IP or agent: the family and token ids are what an investigation needs.
		s.log.WarnContext(ctx, "refresh token reused, family revoked", "family_id", reuse.FamilyID, "token_id", reuse.TokenID, "since_used", reuse.Since)
		return "", "", "", time.Time{}, model.ErrInvalidToken
	}
	if err != nil {
		return "", "", "", time.Time{}, err
	}
	return userID, familyID, next, expires, nil
}

// Revoke is logout: it ends the family of token. A token that is not one, or unknown, succeeds.
func (s *Sessions) Revoke(ctx context.Context, token string) error {
	if !refreshPattern.MatchString(token) {
		return nil
	}
	return s.store.Revoke(ctx, hashToken(token), s.clock())
}

const (
	cleanupBatch = 10_000
	cleanupEvery = 24 * time.Hour
)

// RunCleanup deletes expired tokens once now and then daily until ctx is cancelled; a failure
// is logged and tried again at the next tick.
func (s *Sessions) RunCleanup(ctx context.Context) {
	tick := time.NewTicker(cleanupEvery)
	defer tick.Stop()
	for {
		if n, err := s.Cleanup(ctx, cleanupBatch); err != nil {
			s.log.WarnContext(ctx, "refresh token cleanup failed", "error", err)
		} else if n > 0 {
			s.log.InfoContext(ctx, "deleted expired refresh tokens", "tokens", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Cleanup deletes batches of up to batch tokens until one comes back short, or another
// instance holds the lock.
func (s *Sessions) Cleanup(ctx context.Context, batch int) (total int, err error) {
	for {
		n, locked, err := s.store.DeleteExpired(ctx, batch)
		if err != nil {
			return total, fmt.Errorf("after %d tokens: %w", total, err)
		}
		total += n
		if !locked || n < batch {
			return total, nil
		}
	}
}
