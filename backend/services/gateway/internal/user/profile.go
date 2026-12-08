package user

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/graph/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/session"
)

// needsUser lists the procedures that act for a shopper. Only these get the X-User-Token header:
// a token goes where it is needed and nowhere else.
var needsUser = map[string]bool{
	userv1connect.UserServiceGetProfileProcedure:                    true,
	userv1connect.UserServiceAddChildProcedure:                      true,
	userv1connect.UserServiceUpdateChildProcedure:                   true,
	userv1connect.UserServiceRemoveChildProcedure:                   true,
	userv1connect.UserServiceAddAddressProcedure:                    true,
	userv1connect.UserServiceUpdateAddressProcedure:                 true,
	userv1connect.UserServiceRemoveAddressProcedure:                 true,
	userv1connect.UserServiceSetDefaultAddressProcedure:             true,
	userv1connect.UserServiceUpdateNotificationPreferencesProcedure: true,
	userv1connect.UserServiceSetConsentProcedure:                    true,
	userv1connect.UserServiceRequestAccountDeletionOtpProcedure:     true,
	userv1connect.UserServiceDeleteAccountProcedure:                 true,
	userv1connect.UserServiceExportMyDataProcedure:                  true,
}

// forwardToken adds the verified access token of the request (session.Identity.Token, set only
// when authn found it Valid) to calls that need a user. An anonymous or expired request has none,
// so nothing is sent; user verifies the token again with its own keys.
func forwardToken() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if id := session.From(ctx); needsUser[req.Spec().Procedure] && id.UserID != "" && id.Token != "" {
				req.Header().Set(authn.UserTokenHeader, id.Token)
			}
			return next(ctx, req)
		}
	})
}

// toModel turns user's answers into the model's errors. UNAUTHENTICATED here means the forwarded
// token was refused or the account is not ACTIVE: the client refreshes (and signs in again if that
// is refused too), so it reads as an expired token.
func toModel(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrWrongCode): // UNAUTHENTICATED
		return model.ErrTokenExpired
	case errors.Is(err, ErrExpired): // NOT_FOUND
		return model.ErrNotFound
	case errors.Is(err, ErrInvalid):
		return model.ErrInvalidArgument
	case errors.Is(err, ErrPolicyOutdated):
		return model.ErrPolicyOutdated
	case errors.Is(err, ErrConsentRequired):
		return model.ErrConsentRequired
	case errors.As(err, new(RateLimited)): // RESOURCE_EXHAUSTED: the profile calls only send it for their limits
		return model.ErrLimitReached
	case errors.Is(err, ErrUnavailable):
		return errors.Join(model.ErrUnavailable, err)
	}
	return err
}

func gender(g string) *model.Gender {
	if g == "" {
		return nil
	}
	v := model.Gender(g)
	return &v
}

func childOut(c *userv1.Child) *model.Child {
	return &model.Child{ID: c.GetId(), Nickname: c.GetNickname(), BirthMonth: c.GetBirthMonth(), Gender: gender(c.GetGender())}
}

func addressOut(a *userv1.Address) *model.Address {
	return &model.Address{ID: a.GetId(), Label: a.GetLabel(), RecipientName: a.GetRecipientName(), Phone: a.GetPhone(),
		ProvinceCode: a.GetProvinceCode(), WardCode: a.GetWardCode(), StreetLine: a.GetStreetLine(), IsDefault: a.GetIsDefault()}
}

func prefsOut(ps []*userv1.NotificationPreference) []*model.NotificationPreference {
	out := make([]*model.NotificationPreference, len(ps))
	for i, p := range ps {
		out[i] = &model.NotificationPreference{Topic: model.NotificationTopic(p.GetTopic()), Enabled: p.GetEnabled()}
	}
	return out
}

func consentOut(c *userv1.Consent) *model.Consent {
	out := &model.Consent{Purpose: model.ConsentPurpose(c.GetPurpose()), Granted: c.GetGranted()}
	if v := c.GetPolicyVersion(); v != "" {
		out.PolicyVersion = &v
	}
	if c.GetUpdatedAt() != nil {
		at := c.GetUpdatedAt().AsTime().UTC().Format(time.RFC3339)
		out.UpdatedAt = &at
	}
	return out
}

func divisionsOut(ds []*userv1.Division) []*model.Division {
	out := make([]*model.Division, len(ds))
	for i, d := range ds {
		out[i] = &model.Division{Code: d.GetCode(), Name: d.GetName()}
	}
	return out
}

func genderIn(g *model.Gender) string {
	if g == nil {
		return ""
	}
	return string(*g)
}

// Profile returns the Viewer without its ID.
func (c *Client) Profile(ctx context.Context) (*model.Viewer, error) {
	m, err := call(ctx, c, c.rpc.GetProfile, &userv1.GetProfileRequest{})
	if err != nil {
		return nil, toModel(err)
	}
	v := &model.Viewer{Consents: []*model.Consent{}, Phone: m.GetMaskedPhone(), NotificationPreferences: prefsOut(m.GetNotificationPreferences()),
		Children: make([]*model.Child, len(m.GetChildren())), Addresses: make([]*model.Address, len(m.GetAddresses()))}
	for _, c := range m.GetConsents() {
		v.Consents = append(v.Consents, consentOut(c))
	}
	for i, ch := range m.GetChildren() {
		v.Children[i] = childOut(ch)
	}
	for i, a := range m.GetAddresses() {
		v.Addresses[i] = addressOut(a)
	}
	return v, nil
}

// AddChild stores a child.
func (c *Client) AddChild(ctx context.Context, in model.ChildInput) (*model.Child, error) {
	m, err := call(ctx, c, c.rpc.AddChild, &userv1.AddChildRequest{Nickname: in.Nickname, BirthMonth: in.BirthMonth, Gender: genderIn(in.Gender)})
	if err != nil {
		return nil, toModel(err)
	}
	return childOut(m.GetChild()), nil
}

// UpdateChild replaces a child.
func (c *Client) UpdateChild(ctx context.Context, id string, in model.ChildInput) (*model.Child, error) {
	m, err := call(ctx, c, c.rpc.UpdateChild, &userv1.UpdateChildRequest{Id: id, Nickname: in.Nickname, BirthMonth: in.BirthMonth, Gender: genderIn(in.Gender)})
	if err != nil {
		return nil, toModel(err)
	}
	return childOut(m.GetChild()), nil
}

// RemoveChild deletes a child.
func (c *Client) RemoveChild(ctx context.Context, id string) error {
	_, err := call(ctx, c, c.rpc.RemoveChild, &userv1.RemoveChildRequest{Id: id})
	return toModel(err)
}

// AddAddress stores an address.
func (c *Client) AddAddress(ctx context.Context, in model.AddressInput) (*model.Address, error) {
	m, err := call(ctx, c, c.rpc.AddAddress, &userv1.AddAddressRequest{Label: in.Label, RecipientName: in.RecipientName, Phone: in.Phone,
		ProvinceCode: in.ProvinceCode, WardCode: in.WardCode, StreetLine: in.StreetLine})
	if err != nil {
		return nil, toModel(err)
	}
	return addressOut(m.GetAddress()), nil
}

// UpdateAddress replaces an address.
func (c *Client) UpdateAddress(ctx context.Context, id string, in model.AddressInput) (*model.Address, error) {
	m, err := call(ctx, c, c.rpc.UpdateAddress, &userv1.UpdateAddressRequest{Id: id, Label: in.Label, RecipientName: in.RecipientName, Phone: in.Phone,
		ProvinceCode: in.ProvinceCode, WardCode: in.WardCode, StreetLine: in.StreetLine})
	if err != nil {
		return nil, toModel(err)
	}
	return addressOut(m.GetAddress()), nil
}

// RemoveAddress deletes an address.
func (c *Client) RemoveAddress(ctx context.Context, id string) error {
	_, err := call(ctx, c, c.rpc.RemoveAddress, &userv1.RemoveAddressRequest{Id: id})
	return toModel(err)
}

// SetDefaultAddress makes an address the default.
func (c *Client) SetDefaultAddress(ctx context.Context, id string) (*model.Address, error) {
	m, err := call(ctx, c, c.rpc.SetDefaultAddress, &userv1.SetDefaultAddressRequest{Id: id})
	if err != nil {
		return nil, toModel(err)
	}
	return addressOut(m.GetAddress()), nil
}

// UpdateNotificationPreferences sets the given topics and returns all three.
func (c *Client) UpdateNotificationPreferences(ctx context.Context, prefs []*model.NotificationPreferenceInput) ([]*model.NotificationPreference, error) {
	in := make([]*userv1.NotificationPreference, len(prefs))
	for i, p := range prefs {
		in[i] = &userv1.NotificationPreference{Topic: string(p.Topic), Enabled: p.Enabled}
	}
	m, err := call(ctx, c, c.rpc.UpdateNotificationPreferences, &userv1.UpdateNotificationPreferencesRequest{Preferences: in})
	if err != nil {
		return nil, toModel(err)
	}
	return prefsOut(m.GetPreferences()), nil
}

// SetConsent records the shopper's answer for a purpose.
func (c *Client) SetConsent(ctx context.Context, purpose model.ConsentPurpose, granted bool, policyVersion string) (*model.SetConsentPayload, error) {
	m, err := call(ctx, c, c.rpc.SetConsent, &userv1.SetConsentRequest{Purpose: string(purpose), Granted: granted, PolicyVersion: policyVersion})
	if err != nil {
		return nil, toModel(err)
	}
	return &model.SetConsentPayload{Consent: consentOut(m.GetConsent()), ChildrenDeleted: int(m.GetChildrenDeleted())}, nil
}

// Provinces lists the provinces in force.
func (c *Client) Provinces(ctx context.Context) ([]*model.Division, error) {
	m, err := call(ctx, c, c.rpc.ListProvinces, &userv1.ListProvincesRequest{})
	if err != nil {
		return nil, toModel(err)
	}
	return divisionsOut(m.GetProvinces()), nil
}

// Wards lists the wards in force of a province.
func (c *Client) Wards(ctx context.Context, provinceCode string) ([]*model.Division, error) {
	m, err := call(ctx, c, c.rpc.ListWards, &userv1.ListWardsRequest{ProvinceCode: provinceCode})
	if err != nil {
		return nil, toModel(err)
	}
	return divisionsOut(m.GetWards()), nil
}
