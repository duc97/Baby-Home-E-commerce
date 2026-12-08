package handler

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// ProfileUseCases is the profile side of the service layer (service.Profile). The caller's id is
// always the first argument after ctx and comes from the verified token, never from a message.
type ProfileUseCases interface {
	Get(ctx context.Context, userID string) (model.Profile, error)
	AddChild(ctx context.Context, userID string, in model.Child) (model.Child, error)
	UpdateChild(ctx context.Context, userID string, in model.Child) (model.Child, error)
	RemoveChild(ctx context.Context, userID, id string) error
	AddAddress(ctx context.Context, userID string, in model.Address) (model.Address, error)
	UpdateAddress(ctx context.Context, userID string, in model.Address) (model.Address, error)
	RemoveAddress(ctx context.Context, userID, id string) error
	SetDefaultAddress(ctx context.Context, userID, id string) (model.Address, error)
	SetPrefs(ctx context.Context, userID string, prefs []model.NotificationPref) ([]model.NotificationPref, error)
	SetConsent(ctx context.Context, userID, purpose string, granted bool, version string) (model.SetConsentResult, error)
	Provinces(ctx context.Context) ([]model.Division, error)
	Wards(ctx context.Context, province string) ([]model.Division, error)
	CheckoutAddress(ctx context.Context, userID, id string) (model.CheckoutAddress, error)
}

// TokenVerifier checks the access token the gateway forwards (authn.Issuer).
type TokenVerifier interface {
	Verify(raw string) (userID, sid string, r authn.Result)
}

type callerKey struct{}

type sidKey struct{}

// ForwardedUser puts the user named by a valid X-User-Token in the context. A missing, invalid or
// expired token puts nothing there: the RPCs that need a user then answer UNAUTHENTICATED, and
// the ones that do not (sign-in, reference data) are unaffected. It must run after the service
// token check. The token is never logged.
func ForwardedUser(v TokenVerifier) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if raw := req.Header().Get(authn.UserTokenHeader); raw != "" {
				if id, sid, r := v.Verify(raw); r == authn.Valid {
					ctx = context.WithValue(context.WithValue(ctx, callerKey{}, id), sidKey{}, sid)
				}
			}
			return next(ctx, req)
		}
	})
}

func caller(ctx context.Context) (string, error) {
	if id, _ := ctx.Value(callerKey{}).(string); id != "" {
		return id, nil
	}
	return "", model.ErrUnauthenticated
}

// callerSession is caller and the session id (sid) of the token, for the RPCs that must know the
// session is still live. A token without sid (issued before B4.4) is refused there.
func callerSession(ctx context.Context) (userID, sid string, err error) {
	if userID, err = caller(ctx); err != nil {
		return "", "", err
	}
	if sid, _ = ctx.Value(sidKey{}).(string); sid == "" {
		return "", "", model.ErrUnauthenticated
	}
	return userID, sid, nil
}

func childMsg(c model.Child) *userv1.Child {
	return &userv1.Child{Id: c.ID, Nickname: c.Nickname, BirthMonth: c.BirthMonth, Gender: c.Gender}
}

func addressMsg(a model.Address) *userv1.Address {
	return &userv1.Address{Id: a.ID, Label: a.Label, RecipientName: a.RecipientName, Phone: a.Phone,
		ProvinceCode: a.ProvinceCode, WardCode: a.WardCode, StreetLine: a.StreetLine, IsDefault: a.IsDefault}
}

func prefMsgs(ps []model.NotificationPref) []*userv1.NotificationPreference {
	out := make([]*userv1.NotificationPreference, len(ps))
	for i, p := range ps {
		out[i] = &userv1.NotificationPreference{Topic: p.Topic, Enabled: p.Enabled}
	}
	return out
}

func consentMsg(c model.Consent) *userv1.Consent {
	m := &userv1.Consent{Purpose: c.Purpose, Granted: c.Granted, PolicyVersion: c.PolicyVersion}
	if !c.UpdatedAt.IsZero() {
		m.UpdatedAt = timestamppb.New(c.UpdatedAt)
	}
	return m
}

func divisionMsgs(ds []model.Division) []*userv1.Division {
	out := make([]*userv1.Division, len(ds))
	for i, d := range ds {
		out[i] = &userv1.Division{Code: d.Code, Name: d.Name}
	}
	return out
}

// GetProfile implements UserService.GetProfile.
func (s *UserServer) GetProfile(ctx context.Context, _ *connect.Request[userv1.GetProfileRequest]) (*connect.Response[userv1.GetProfileResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	p, err := s.profile.Get(ctx, uid)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	out := &userv1.GetProfileResponse{MaskedPhone: p.MaskedPhone, NotificationPreferences: prefMsgs(p.Prefs), IsStaff: p.IsStaff}
	for _, c := range p.Consents {
		out.Consents = append(out.Consents, consentMsg(c))
	}
	for _, c := range p.Children {
		out.Children = append(out.Children, childMsg(c))
	}
	for _, a := range p.Addresses {
		out.Addresses = append(out.Addresses, addressMsg(a))
	}
	return connect.NewResponse(out), nil
}

// AddChild implements UserService.AddChild.
func (s *UserServer) AddChild(ctx context.Context, req *connect.Request[userv1.AddChildRequest]) (*connect.Response[userv1.AddChildResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	m := req.Msg
	c, err := s.profile.AddChild(ctx, uid, model.Child{Nickname: m.GetNickname(), BirthMonth: m.GetBirthMonth(), Gender: m.GetGender()})
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.AddChildResponse{Child: childMsg(c)}), nil
}

// UpdateChild implements UserService.UpdateChild.
func (s *UserServer) UpdateChild(ctx context.Context, req *connect.Request[userv1.UpdateChildRequest]) (*connect.Response[userv1.UpdateChildResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	m := req.Msg
	c, err := s.profile.UpdateChild(ctx, uid, model.Child{ID: m.GetId(), Nickname: m.GetNickname(), BirthMonth: m.GetBirthMonth(), Gender: m.GetGender()})
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.UpdateChildResponse{Child: childMsg(c)}), nil
}

// RemoveChild implements UserService.RemoveChild.
func (s *UserServer) RemoveChild(ctx context.Context, req *connect.Request[userv1.RemoveChildRequest]) (*connect.Response[userv1.RemoveChildResponse], error) {
	uid, err := caller(ctx)
	if err == nil {
		err = s.profile.RemoveChild(ctx, uid, req.Msg.GetId())
	}
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RemoveChildResponse{}), nil
}

// AddAddress implements UserService.AddAddress.
func (s *UserServer) AddAddress(ctx context.Context, req *connect.Request[userv1.AddAddressRequest]) (*connect.Response[userv1.AddAddressResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	m := req.Msg
	a, err := s.profile.AddAddress(ctx, uid, model.Address{Label: m.GetLabel(), RecipientName: m.GetRecipientName(), Phone: m.GetPhone(), ProvinceCode: m.GetProvinceCode(), WardCode: m.GetWardCode(), StreetLine: m.GetStreetLine()})
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.AddAddressResponse{Address: addressMsg(a)}), nil
}

// UpdateAddress implements UserService.UpdateAddress.
func (s *UserServer) UpdateAddress(ctx context.Context, req *connect.Request[userv1.UpdateAddressRequest]) (*connect.Response[userv1.UpdateAddressResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	m := req.Msg
	a, err := s.profile.UpdateAddress(ctx, uid, model.Address{ID: m.GetId(), Label: m.GetLabel(), RecipientName: m.GetRecipientName(), Phone: m.GetPhone(), ProvinceCode: m.GetProvinceCode(), WardCode: m.GetWardCode(), StreetLine: m.GetStreetLine()})
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.UpdateAddressResponse{Address: addressMsg(a)}), nil
}

// RemoveAddress implements UserService.RemoveAddress.
func (s *UserServer) RemoveAddress(ctx context.Context, req *connect.Request[userv1.RemoveAddressRequest]) (*connect.Response[userv1.RemoveAddressResponse], error) {
	uid, err := caller(ctx)
	if err == nil {
		err = s.profile.RemoveAddress(ctx, uid, req.Msg.GetId())
	}
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.RemoveAddressResponse{}), nil
}

// SetDefaultAddress implements UserService.SetDefaultAddress.
func (s *UserServer) SetDefaultAddress(ctx context.Context, req *connect.Request[userv1.SetDefaultAddressRequest]) (*connect.Response[userv1.SetDefaultAddressResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	a, err := s.profile.SetDefaultAddress(ctx, uid, req.Msg.GetId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.SetDefaultAddressResponse{Address: addressMsg(a)}), nil
}

// UpdateNotificationPreferences implements UserService.UpdateNotificationPreferences.
func (s *UserServer) UpdateNotificationPreferences(ctx context.Context, req *connect.Request[userv1.UpdateNotificationPreferencesRequest]) (*connect.Response[userv1.UpdateNotificationPreferencesResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	in := make([]model.NotificationPref, len(req.Msg.GetPreferences()))
	for i, p := range req.Msg.GetPreferences() {
		in[i] = model.NotificationPref{Topic: p.GetTopic(), Enabled: p.GetEnabled()}
	}
	out, err := s.profile.SetPrefs(ctx, uid, in)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.UpdateNotificationPreferencesResponse{Preferences: prefMsgs(out)}), nil
}

// SetConsent implements UserService.SetConsent.
func (s *UserServer) SetConsent(ctx context.Context, req *connect.Request[userv1.SetConsentRequest]) (*connect.Response[userv1.SetConsentResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	m := req.Msg
	res, err := s.profile.SetConsent(ctx, uid, m.GetPurpose(), m.GetGranted(), m.GetPolicyVersion())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.SetConsentResponse{Consent: consentMsg(res.Consent), ChildrenDeleted: int32(res.ChildrenDeleted)}), nil // #nosec G115 -- at most MaxChildren
}

// ListProvinces implements UserService.ListProvinces.
func (s *UserServer) ListProvinces(ctx context.Context, _ *connect.Request[userv1.ListProvincesRequest]) (*connect.Response[userv1.ListProvincesResponse], error) {
	ds, err := s.profile.Provinces(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.ListProvincesResponse{Provinces: divisionMsgs(ds)}), nil
}

// ListWards implements UserService.ListWards.
func (s *UserServer) ListWards(ctx context.Context, req *connect.Request[userv1.ListWardsRequest]) (*connect.Response[userv1.ListWardsResponse], error) {
	ds, err := s.profile.Wards(ctx, req.Msg.GetProvinceCode())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.ListWardsResponse{Wards: divisionMsgs(ds)}), nil
}

// GetCheckoutAddress implements UserService.GetCheckoutAddress.
func (s *UserServer) GetCheckoutAddress(ctx context.Context, req *connect.Request[userv1.GetCheckoutAddressRequest]) (*connect.Response[userv1.GetCheckoutAddressResponse], error) {
	uid, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	a, err := s.profile.CheckoutAddress(ctx, uid, req.Msg.GetAddressId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&userv1.GetCheckoutAddressResponse{Address: addressMsg(a.Address), ProvinceName: a.ProvinceName, WardName: a.WardName}), nil
}

// profileError maps the profile sentinels; ok is false for any other error.
func profileError(err error) (*connect.Error, bool) {
	switch {
	case errors.Is(err, model.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated")), true
	case errors.Is(err, model.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("not found")), true
	case errors.Is(err, model.ErrLimitReached):
		return connect.NewError(connect.CodeResourceExhausted, errors.New("limit reached")), true
	case errors.Is(err, model.ErrRoleHeld):
		return reasoned("ROLE_HELD", "account holds a role"), true
	}
	return nil, false
}
