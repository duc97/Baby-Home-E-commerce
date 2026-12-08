package user

import (
	"context"
	"errors"

	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// accountErr is toModel plus what only the account calls can answer: a role held, a wrong or
// expired code, a limit on codes, and a code that could not be sent.
func accountErr(err error) error {
	switch {
	case errors.Is(err, ErrRoleHeld):
		return model.ErrRoleHeld
	case errors.Is(err, ErrBadOTP): // before ErrWrongCode, which toModel reads as an expired access token
		return model.ErrInvalidOTP
	case errors.Is(err, ErrExpired): // NOT_FOUND: only an unknown or used-up request can be
		return model.ErrOTPExpired
	case errors.As(err, new(RateLimited)):
		return model.ErrRateLimited
	case errors.Is(err, ErrTryLater):
		return errors.Join(model.ErrUnavailable, err)
	}
	return toModel(err)
}

// RequestAccountDeletionOtp has user send a code to the shopper's own phone.
func (c *Client) RequestAccountDeletionOtp(ctx context.Context) (string, error) {
	m, err := call(ctx, c, c.rpc.RequestAccountDeletionOtp, &userv1.RequestAccountDeletionOtpRequest{})
	if err != nil {
		return "", accountErr(err)
	}
	return m.GetRequestId(), nil
}

// DeleteAccount deletes the account when the code is right.
func (c *Client) DeleteAccount(ctx context.Context, requestID, otp string) error {
	_, err := call(ctx, c, c.rpc.DeleteAccount, &userv1.DeleteAccountRequest{RequestId: requestID, Otp: otp})
	return accountErr(err)
}

// ExportMyData returns everything user holds about the shopper. The caller maps the errors: the
// REST handler has its own words.
func (c *Client) ExportMyData(ctx context.Context) (*userv1.ExportMyDataResponse, error) {
	return call(ctx, c, c.rpc.ExportMyData, &userv1.ExportMyDataRequest{})
}

// IsStaff says whether the signed-in shopper holds a staff role. Only a hint for the storefront's menu: the staff API
// authorizes by the admin token, which this answer is not.
func (c *Client) IsStaff(ctx context.Context) (bool, error) {
	m, err := call(ctx, c, c.rpc.GetProfile, &userv1.GetProfileRequest{})
	if err != nil {
		return false, err
	}
	return m.GetIsStaff(), nil
}
