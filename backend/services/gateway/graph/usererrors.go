package graph

import (
	"errors"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
)

// accountRefusals are the user service's refusals a shopper can act on: they are data in the payload's userErrors
// (docs/backend-plan.html §3.3), not entries of `errors`. NOT_FOUND here is a child or address of the shopper's that is
// gone (a stale list). Everything else (BAD_USER_INPUT, RATE_LIMITED, UNAUTHENTICATED, an outage) stays an error.
var accountRefusals = []struct {
	err  error
	code model.AccountUserErrorCode
	msg  string
}{
	{model.ErrNotFound, model.AccountUserErrorCodeNotFound, "not found"},
	{model.ErrLimitReached, model.AccountUserErrorCodeLimitReached, "limit reached"},
	{model.ErrConsentRequired, model.AccountUserErrorCodeConsentRequired, "consent required"},
	{model.ErrPolicyOutdated, model.AccountUserErrorCodePolicyOutdated, "policy version outdated"},
	{model.ErrRoleHeld, model.AccountUserErrorCodeRoleHeld, "revoke the role before deleting the account"},
	{model.ErrInvalidOTP, model.AccountUserErrorCodeInvalidOtp, "the code is wrong"},
	{model.ErrOTPExpired, model.AccountUserErrorCodeOtpExpired, "the code has expired"},
}

// accountRefusal is the user error err stands for, or (nil, err) when it is not a refusal.
func accountRefusal(err error) ([]*model.AccountUserError, error) {
	for _, r := range accountRefusals {
		if errors.Is(err, r.err) {
			return []*model.AccountUserError{{Code: r.code, Message: r.msg}}, nil
		}
	}
	return nil, err
}

// wishlistRefusal is accountRefusal for the wishlist: only its limit is a refusal. A product catalog does not show
// stays NOT_FOUND in errors, like an unknown SKU for addToCart: it is a catalog id, not the shopper's own record.
func wishlistRefusal(err error) ([]*model.WishlistUserError, error) {
	if errors.Is(err, model.ErrLimitReached) {
		return []*model.WishlistUserError{{Code: model.WishlistUserErrorCodeLimitReached, Message: "limit reached"}}, nil
	}
	return nil, err
}
