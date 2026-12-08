package user

import (
	"context"
	"errors"
	"time"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
)

// AdminSession is what a staff sign-in or refresh opens. SessionToken is empty after a refresh:
// the session does not change then.
type AdminSession struct {
	AccessToken    string
	AccessExpires  time.Time
	SessionToken   string
	SessionExpires time.Time
	Roles          []string
}

func adminSession(m *userv1.AdminSession) (AdminSession, error) {
	if m.GetAccessToken() == "" { // never sign staff in with an empty cookie
		return AdminSession{}, errors.Join(ErrUnavailable, errors.New("user returned no token"))
	}
	return AdminSession{m.GetAccessToken(), m.GetAccessExpiresAt().AsTime(), m.GetSessionToken(), m.GetSessionExpiresAt().AsTime(), m.GetRoles()}, nil
}

// BeginAdminRegistration starts a passkey enrollment; options is the browser's creation options, as user sent them.
func (c *Client) BeginAdminRegistration(ctx context.Context, enrollCode string) (ceremonyID string, options []byte, err error) {
	m, err := call(ctx, c, c.rpc.BeginAdminRegistration, &userv1.BeginAdminRegistrationRequest{EnrollCode: enrollCode})
	if err != nil {
		return "", nil, err
	}
	return m.GetCeremonyId(), m.GetOptions(), nil
}

// FinishAdminRegistration stores the passkey; credential is the browser's JSON, passed through.
func (c *Client) FinishAdminRegistration(ctx context.Context, ceremonyID, otp string, credential []byte) error {
	_, err := call(ctx, c, c.rpc.FinishAdminRegistration, &userv1.FinishAdminRegistrationRequest{CeremonyId: ceremonyID, Otp: otp, Credential: credential})
	return err
}

// BeginAdminLogin returns the browser's request options for a discoverable passkey.
func (c *Client) BeginAdminLogin(ctx context.Context) (ceremonyID string, options []byte, err error) {
	m, err := call(ctx, c, c.rpc.BeginAdminLogin, &userv1.BeginAdminLoginRequest{})
	if err != nil {
		return "", nil, err
	}
	return m.GetCeremonyId(), m.GetOptions(), nil
}

// FinishAdminLogin verifies the assertion and opens the staff session.
func (c *Client) FinishAdminLogin(ctx context.Context, ceremonyID string, credential []byte) (AdminSession, error) {
	m, err := call(ctx, c, c.rpc.FinishAdminLogin, &userv1.FinishAdminLoginRequest{CeremonyId: ceremonyID, Credential: credential})
	if err != nil {
		return AdminSession{}, err
	}
	s, err := adminSession(m.GetSession())
	if err == nil && s.SessionToken == "" {
		err = errors.Join(ErrUnavailable, errors.New("user returned no session token"))
	}
	return s, err
}

// RefreshAdminSession trades a session token for a new access token.
func (c *Client) RefreshAdminSession(ctx context.Context, sessionToken string) (AdminSession, error) {
	m, err := call(ctx, c, c.rpc.RefreshAdminSession, &userv1.RefreshAdminSessionRequest{SessionToken: sessionToken})
	if err != nil {
		return AdminSession{}, err
	}
	return adminSession(m.GetSession())
}

// RevokeAdminSession ends the session; an unknown token is a success.
func (c *Client) RevokeAdminSession(ctx context.Context, sessionToken string) error {
	_, err := call(ctx, c, c.rpc.RevokeAdminSession, &userv1.RevokeAdminSessionRequest{SessionToken: sessionToken})
	return err
}
