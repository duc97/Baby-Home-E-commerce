package service

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// ProfileStore is the storage of children, addresses and preferences (repository.Profile). Every
// call is scoped to userID; a missing or not ACTIVE user is model.ErrUnauthenticated, another
// user's row or a missing one model.ErrNotFound, a full list model.ErrLimitReached and a ward that
// is not a current ward of the province model.ErrInvalidArgument.
type ProfileStore interface {
	Get(ctx context.Context, userID string) (phone string, p model.Profile, err error)
	AddChild(ctx context.Context, userID string, c model.Child) (model.Child, error)
	UpdateChild(ctx context.Context, userID string, c model.Child) (model.Child, error)
	RemoveChild(ctx context.Context, userID, id string) error
	AddAddress(ctx context.Context, userID string, a model.Address) (model.Address, error)
	UpdateAddress(ctx context.Context, userID string, a model.Address) (model.Address, error)
	RemoveAddress(ctx context.Context, userID, id string) error
	SetDefaultAddress(ctx context.Context, userID, id string) (model.Address, error)
	SetPrefs(ctx context.Context, userID string, prefs []model.NotificationPref) ([]model.NotificationPref, error)
	SetConsent(ctx context.Context, userID, purpose string, granted bool, version string) (model.SetConsentResult, error)
	Provinces(ctx context.Context) ([]model.Division, error)
	Wards(ctx context.Context, province string) ([]model.Division, error)
	CheckoutAddress(ctx context.Context, userID, id string) (model.CheckoutAddress, error)
}

// maxChildAgeYears: this is a shop for babies and young children, and a child profile is data we
// would rather not hold for someone old enough to be a customer themselves.
const maxChildAgeYears = 18

// A notification topic nobody has chosen on yet: orders and tips on, promotions off until marketing
// consent exists (B4.5b decides how PROMO and the MARKETING consent relate).
var defaultPrefs = []model.NotificationPref{{Topic: "ORDER", Enabled: true}, {Topic: "TIP", Enabled: true}, {Topic: "PROMO", Enabled: false}}

// Profile validates the input and applies the rules; the SQL is in the store.
type Profile struct {
	store ProfileStore
	clock func() time.Time
}

// NewProfile returns the service.
func NewProfile(store ProfileStore, clock func() time.Time) *Profile {
	return &Profile{store: store, clock: clock}
}

// vietnam is the clock of the shoppers: "this month" must not flip at 17:00 UTC.
var vietnam = time.FixedZone("ICT", 7*3600)

// text returns s trimmed when it is 1..max characters of valid text without control characters
// (Postgres counts characters, as the CHECKs do, and refuses a NUL byte outright). Format characters (Cf: bidi overrides, zero-width) are refused too: they hide text from a reader.
func text(s string, maxLen int) (string, bool) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	return s, utf8.ValidString(s) && n >= 1 && n <= maxLen && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

func validID(id string) bool { _, err := uuid.Parse(id); return err == nil && len(id) == 36 }

func (p *Profile) child(in model.Child) (model.Child, error) {
	nick, ok := text(in.Nickname, 40)
	born, err := time.ParseInLocation("2006-01", in.BirthMonth, vietnam)
	now := p.clock().In(vietnam)
	oldest := time.Date(now.Year()-maxChildAgeYears, now.Month(), 1, 0, 0, 0, 0, vietnam)
	if !ok || err != nil || born.After(now) || born.Before(oldest) || in.Gender != "" && in.Gender != "FEMALE" && in.Gender != "MALE" {
		return model.Child{}, model.ErrInvalidArgument
	}
	return model.Child{ID: in.ID, Nickname: nick, BirthMonth: born.Format("2006-01"), Gender: in.Gender}, nil
}

func (p *Profile) address(in model.Address) (model.Address, error) {
	l, ok1 := text(in.Label, 40)
	rn, ok2 := text(in.RecipientName, 100)
	sl, ok3 := text(in.StreetLine, 200)
	pv, ok4 := text(in.ProvinceCode, 20)
	wd, ok5 := text(in.WardCode, 20)
	ph, err := model.NormalizePhone(in.Phone)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || err != nil {
		return model.Address{}, model.ErrInvalidArgument
	}
	return model.Address{ID: in.ID, Label: l, RecipientName: rn, Phone: ph, ProvinceCode: pv, WardCode: wd, StreetLine: sl}, nil
}

// MaskPhone shows the country code, the first digit and the last three: "+84 9** *** 678".
func MaskPhone(e164 string) string {
	d, ok := strings.CutPrefix(e164, "+84")
	if !ok || len(d) != 9 {
		return "***"
	}
	return "+84 " + d[:1] + "** *** " + d[6:]
}

// Get returns the profile of userID, with every notification topic present.
func (p *Profile) Get(ctx context.Context, userID string) (model.Profile, error) {
	phone, out, err := p.store.Get(ctx, userID)
	if err != nil {
		return model.Profile{}, err
	}
	out.MaskedPhone = MaskPhone(phone)
	out.Prefs = withDefaults(out.Prefs)
	out.Consents = withConsentDefaults(out.Consents)
	return out, nil
}

func withDefaults(stored []model.NotificationPref) []model.NotificationPref {
	out := make([]model.NotificationPref, len(defaultPrefs))
	for i, d := range defaultPrefs {
		out[i] = d
		for _, s := range stored {
			if s.Topic == d.Topic {
				out[i].Enabled = s.Enabled
			}
		}
	}
	return out
}

// withConsentDefaults lists the settable purposes in order, each with the stored answer or, when
// the shopper never answered, "not granted". TERMS is not a choice and is left out.
func withConsentDefaults(stored []model.Consent) []model.Consent {
	out := make([]model.Consent, len(model.SettablePurposes))
	for i, purpose := range model.SettablePurposes {
		out[i] = model.Consent{Purpose: purpose}
		for _, c := range stored {
			if c.Purpose == purpose {
				out[i] = c
			}
		}
	}
	return out
}

// SetConsent records the shopper's answer for one settable purpose, shown against the current policy version.
func (p *Profile) SetConsent(ctx context.Context, userID, purpose string, granted bool, version string) (model.SetConsentResult, error) {
	if !slices.Contains(model.SettablePurposes, purpose) {
		return model.SetConsentResult{}, model.ErrInvalidArgument
	}
	if version != model.PolicyVersion {
		return model.SetConsentResult{}, model.ErrPolicyOutdated
	}
	return p.store.SetConsent(ctx, userID, purpose, granted, version)
}

// AddChild stores a child of userID.
func (p *Profile) AddChild(ctx context.Context, userID string, in model.Child) (model.Child, error) {
	in.ID = ""
	c, err := p.child(in)
	if err != nil {
		return c, err
	}
	return p.store.AddChild(ctx, userID, c)
}

// UpdateChild replaces a child of userID.
func (p *Profile) UpdateChild(ctx context.Context, userID string, in model.Child) (model.Child, error) {
	c, err := p.child(in)
	if err != nil || !validID(in.ID) {
		return c, model.ErrInvalidArgument
	}
	return p.store.UpdateChild(ctx, userID, c)
}

// RemoveChild deletes a child of userID.
func (p *Profile) RemoveChild(ctx context.Context, userID, id string) error {
	if !validID(id) {
		return model.ErrNotFound // not a UUID: no such row, and Postgres would raise a type error
	}
	return p.store.RemoveChild(ctx, userID, id)
}

// AddAddress stores an address of userID.
func (p *Profile) AddAddress(ctx context.Context, userID string, in model.Address) (model.Address, error) {
	in.ID = ""
	a, err := p.address(in)
	if err != nil {
		return a, err
	}
	return p.store.AddAddress(ctx, userID, a)
}

// UpdateAddress replaces an address of userID.
func (p *Profile) UpdateAddress(ctx context.Context, userID string, in model.Address) (model.Address, error) {
	a, err := p.address(in)
	if err != nil || !validID(in.ID) {
		return a, model.ErrInvalidArgument
	}
	return p.store.UpdateAddress(ctx, userID, a)
}

// RemoveAddress deletes an address of userID.
func (p *Profile) RemoveAddress(ctx context.Context, userID, id string) error {
	if !validID(id) {
		return model.ErrNotFound
	}
	return p.store.RemoveAddress(ctx, userID, id)
}

// SetDefaultAddress makes an address of userID the default.
func (p *Profile) SetDefaultAddress(ctx context.Context, userID, id string) (model.Address, error) {
	if !validID(id) {
		return model.Address{}, model.ErrNotFound
	}
	return p.store.SetDefaultAddress(ctx, userID, id)
}

// SetPrefs applies one to three topics, each at most once, and returns all three.
func (p *Profile) SetPrefs(ctx context.Context, userID string, prefs []model.NotificationPref) ([]model.NotificationPref, error) {
	seen := map[string]bool{}
	for _, x := range prefs {
		known := x.Topic == "ORDER" || x.Topic == "TIP" || x.Topic == "PROMO"
		if !known || seen[x.Topic] {
			return nil, model.ErrInvalidArgument
		}
		seen[x.Topic] = true
	}
	if len(prefs) == 0 {
		return nil, model.ErrInvalidArgument
	}
	stored, err := p.store.SetPrefs(ctx, userID, prefs)
	return withDefaults(stored), err
}

// Provinces and Wards are public reference data.
func (p *Profile) Provinces(ctx context.Context) ([]model.Division, error) {
	return p.store.Provinces(ctx)
}

// Wards returns the wards in force of a province; an unknown or malformed code has none.
func (p *Profile) Wards(ctx context.Context, province string) ([]model.Division, error) {
	pv, ok := text(province, 20)
	if !ok {
		return []model.Division{}, nil
	}
	return p.store.Wards(ctx, pv)
}

// CheckoutAddress returns the address id of userID with its division names.
func (p *Profile) CheckoutAddress(ctx context.Context, userID, id string) (model.CheckoutAddress, error) {
	if !validID(id) {
		return model.CheckoutAddress{}, model.ErrNotFound
	}
	return p.store.CheckoutAddress(ctx, userID, id)
}
