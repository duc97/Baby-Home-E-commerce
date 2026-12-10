package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository/sqlcdb"
)

// Profile keeps children, addresses and notification preferences (database-design.html §3). Every
// write is one transaction that starts by locking the caller's ACTIVE user row (sqlcdb.LockActiveUser).
type Profile struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewProfile uses the pool.
func NewProfile(pool *pgxpool.Pool) *Profile { return &Profile{pool: pool, q: sqlcdb.New(pool)} }

// tx runs fn in a transaction that holds the lock on the caller's row; a missing or not ACTIVE
// user is model.ErrUnauthenticated before fn runs.
func (r *Profile) tx(ctx context.Context, userID string, fn func(q *sqlcdb.Queries) error) error {
	return r.txWith(ctx, userID, func(q *sqlcdb.Queries, _ outbox.Execer) error { return fn(q) })
}

// txWith is tx for a write that also needs the transaction itself (an outbox row).
func (r *Profile) txWith(ctx context.Context, userID string, fn func(q *sqlcdb.Queries, db outbox.Execer) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if _, err := q.LockActiveUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrUnauthenticated
		} else if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		return fn(q, tx)
	})
}

// Get returns the phone (nil when the user is not ACTIVE: model.ErrUnauthenticated) and the rows.
func (r *Profile) Get(ctx context.Context, userID string) (phone string, p model.Profile, err error) {
	ph, err := r.q.GetActiveUserPhone(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && ph == nil {
		return "", p, model.ErrUnauthenticated
	}
	if err != nil {
		return "", p, fmt.Errorf("get user phone: %w", err)
	}
	kids, err := r.q.ListChildren(ctx, userID)
	if err != nil {
		return "", p, fmt.Errorf("list children: %w", err)
	}
	addrs, err := r.q.ListAddresses(ctx, userID)
	if err != nil {
		return "", p, fmt.Errorf("list addresses: %w", err)
	}
	prefs, err := r.q.ListNotificationPrefs(ctx, userID)
	if err != nil {
		return "", p, fmt.Errorf("list notification preferences: %w", err)
	}
	if p.Consents, err = r.consents(ctx, userID); err != nil {
		return "", p, err
	}
	if p.IsStaff, err = r.q.IsStaff(ctx, userID); err != nil {
		return "", p, fmt.Errorf("check staff role: %w", err)
	}
	p.Children, p.Addresses, p.Prefs = make([]model.Child, len(kids)), make([]model.Address, len(addrs)), make([]model.NotificationPref, len(prefs))
	for i, k := range kids {
		p.Children[i] = toChild(sqlcdb.InsertChildRow(k))
	}
	for i, a := range addrs {
		p.Addresses[i] = toAddress(sqlcdb.InsertAddressRow(a))
	}
	for i, x := range prefs {
		p.Prefs[i] = model.NotificationPref{Topic: x.Topic, Enabled: x.Enabled}
	}
	return *ph, p, nil
}

func toChild(r sqlcdb.InsertChildRow) model.Child {
	c := model.Child{ID: r.ID, Nickname: r.Nickname, BirthMonth: r.BirthMonth}
	if r.Gender != nil {
		c.Gender = *r.Gender
	}
	return c
}

func toAddress(r sqlcdb.InsertAddressRow) model.Address {
	return model.Address{ID: r.ID, Label: r.Label, RecipientName: r.RecipientName, Phone: r.PhoneE164,
		ProvinceCode: r.ProvinceCode, WardCode: r.WardCode, StreetLine: r.StreetLine, IsDefault: r.IsDefault}
}

func genderArg(g string) *string {
	if g == "" {
		return nil
	}
	return &g
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrNotFound
	}
	return err
}

// AddChild stores c (its ID is ignored: a new UUIDv7) when the user has granted CHILD_DATA, unless
// they already have model.MaxChildren.
func (r *Profile) AddChild(ctx context.Context, userID string, c model.Child) (out model.Child, err error) {
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	err = r.txWith(ctx, userID, func(q *sqlcdb.Queries, db outbox.Execer) error {
		if err := childDataGranted(ctx, q, userID); err != nil {
			return err
		}
		if n, err := q.CountChildren(ctx, userID); err != nil {
			return fmt.Errorf("count children: %w", err)
		} else if n >= model.MaxChildren {
			return model.ErrLimitReached
		}
		row, err := q.InsertChild(ctx, sqlcdb.InsertChildParams{ID: id.String(), UserID: userID, Nickname: c.Nickname, BirthMonth: c.BirthMonth, Gender: genderArg(c.Gender)})
		out = toChild(row)
		if err != nil {
			return wrap("insert child", err)
		}
		return r.profileChanged(ctx, q, db, userID, time.Now())
	})
	return out, err
}

// UpdateChild replaces the child c.ID of the user, who must have granted CHILD_DATA.
func (r *Profile) UpdateChild(ctx context.Context, userID string, c model.Child) (out model.Child, err error) {
	err = r.txWith(ctx, userID, func(q *sqlcdb.Queries, db outbox.Execer) error {
		if err := childDataGranted(ctx, q, userID); err != nil {
			return err
		}
		row, err := q.UpdateChild(ctx, sqlcdb.UpdateChildParams{ID: c.ID, UserID: userID, Nickname: c.Nickname, BirthMonth: c.BirthMonth, Gender: genderArg(c.Gender)})
		out = toChild(sqlcdb.InsertChildRow(row))
		if err != nil {
			return wrap("update child", notFound(err))
		}
		return r.profileChanged(ctx, q, db, userID, time.Now())
	})
	return out, err
}

// RemoveChild deletes the child id of the user.
func (r *Profile) RemoveChild(ctx context.Context, userID, id string) error {
	return r.txWith(ctx, userID, func(q *sqlcdb.Queries, db outbox.Execer) error {
		n, err := q.DeleteChild(ctx, sqlcdb.DeleteChildParams{ID: id, UserID: userID})
		if err == nil && n == 0 {
			return model.ErrNotFound
		}
		if err != nil {
			return wrap("delete child", err)
		}
		return r.profileChanged(ctx, q, db, userID, time.Now())
	})
}

// profileChanged appends user.profile_changed: the whole current answer, empty unless both PERSONALIZATION and CHILD_DATA are granted
// now. Call it after the user's lock, in the transaction that made the change, so the answer cannot be stale when another write follows.
func (r *Profile) profileChanged(ctx context.Context, q *sqlcdb.Queries, db outbox.Execer, userID string, now time.Time) error {
	for _, p := range []string{model.ConsentPersonalization, model.ConsentChildData} {
		c, err := q.LatestConsent(ctx, sqlcdb.LatestConsentParams{UserID: userID, Purpose: p})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !c.Granted {
			return r.appendProfile(ctx, db, userID, now, nil)
		} else if err != nil {
			return fmt.Errorf("read consent: %w", err)
		}
	}
	months, err := q.ListChildMonths(ctx, sqlcdb.ListChildMonthsParams{Today: now.Format(time.DateOnly), UserID: userID})
	if err != nil {
		return fmt.Errorf("list child ages: %w", err)
	}
	return r.appendProfile(ctx, db, userID, now, model.AgeBands(toInts(months)))
}

func toInts(in []int32) []int {
	out := make([]int, len(in))
	for i, v := range in {
		out[i] = int(v)
	}
	return out
}

func (r *Profile) appendProfile(ctx context.Context, db outbox.Execer, userID string, now time.Time, bands []string) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return outbox.Append(ctx, db, "user", userID, "user.profile_changed", &eventsv1.UserProfileChanged{EventId: id.String(), OccurredAt: timestamppb.New(now), UserId: userID, AgeBands: bands})
}

// RepublishBands repeats the profile of every user with a child that moved into a new age band in the 7 days up to today: the bands
// move with time, and nothing else tells the AI side. It is safe to run any number of times and on every instance; each user is read under
// their own lock, so a withdrawal cannot be overtaken by a stale answer. A user that is no longer ACTIVE is skipped.
func (r *Profile) RepublishBands(ctx context.Context, today time.Time) (int, error) {
	users, err := r.q.ListUsersWithNewBand(ctx, today.Format(time.DateOnly))
	if err != nil {
		return 0, fmt.Errorf("list users with a new band: %w", err)
	}
	n := 0
	for _, u := range users {
		err := r.txWith(ctx, u, func(q *sqlcdb.Queries, db outbox.Execer) error { return r.profileChanged(ctx, q, db, u, today) })
		switch {
		case errors.Is(err, model.ErrUnauthenticated):
		case err != nil:
			return n, fmt.Errorf("republish profile: %w", err)
		default:
			n++
		}
	}
	return n, nil
}

// wrap adds context to an unexpected error and leaves the model's sentinels as they are.
func wrap(what string, err error) error {
	if err == nil || errors.Is(err, model.ErrNotFound) || errors.Is(err, model.ErrInvalidArgument) || errors.Is(err, model.ErrLimitReached) || errors.Is(err, model.ErrConsentRequired) {
		return err
	}
	return fmt.Errorf("%s: %w", what, err)
}

// currentWard says whether the ward is in force and belongs to the province, which the foreign
// key alone does not (it ignores effective_to).
func currentWard(ctx context.Context, q *sqlcdb.Queries, a model.Address) error {
	ok, err := q.WardIsCurrent(ctx, sqlcdb.WardIsCurrentParams{WardCode: a.WardCode, ProvinceCode: a.ProvinceCode})
	if err != nil {
		return fmt.Errorf("check ward: %w", err)
	}
	if !ok {
		return model.ErrInvalidArgument
	}
	return nil
}

// AddAddress stores a (its ID and IsDefault are ignored) unless the user already has
// model.MaxAddresses; the first address becomes the default.
func (r *Profile) AddAddress(ctx context.Context, userID string, a model.Address) (out model.Address, err error) {
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	err = r.tx(ctx, userID, func(q *sqlcdb.Queries) error {
		n, err := q.CountAddresses(ctx, userID)
		if err != nil {
			return fmt.Errorf("count addresses: %w", err)
		}
		if n >= model.MaxAddresses {
			return model.ErrLimitReached
		}
		if err := currentWard(ctx, q, a); err != nil {
			return err
		}
		row, err := q.InsertAddress(ctx, sqlcdb.InsertAddressParams{ID: id.String(), UserID: userID, Label: a.Label, RecipientName: a.RecipientName,
			PhoneE164: a.Phone, ProvinceCode: a.ProvinceCode, WardCode: a.WardCode, StreetLine: a.StreetLine, IsDefault: n == 0})
		out = toAddress(row)
		return wrap("insert address", err)
	})
	return out, err
}

// UpdateAddress replaces the address a.ID of the user, keeping its default flag.
func (r *Profile) UpdateAddress(ctx context.Context, userID string, a model.Address) (out model.Address, err error) {
	err = r.tx(ctx, userID, func(q *sqlcdb.Queries) error {
		if err := currentWard(ctx, q, a); err != nil {
			return err
		}
		row, err := q.UpdateAddress(ctx, sqlcdb.UpdateAddressParams{ID: a.ID, UserID: userID, Label: a.Label, RecipientName: a.RecipientName,
			PhoneE164: a.Phone, ProvinceCode: a.ProvinceCode, WardCode: a.WardCode, StreetLine: a.StreetLine})
		out = toAddress(sqlcdb.InsertAddressRow(row))
		return wrap("update address", notFound(err))
	})
	return out, err
}

// RemoveAddress deletes the address id of the user; if it was the default the oldest remaining one becomes it.
func (r *Profile) RemoveAddress(ctx context.Context, userID, id string) error {
	return r.tx(ctx, userID, func(q *sqlcdb.Queries) error {
		n, err := q.DeleteAddress(ctx, sqlcdb.DeleteAddressParams{ID: id, UserID: userID})
		if err != nil {
			return fmt.Errorf("delete address: %w", err)
		}
		if n == 0 {
			return model.ErrNotFound
		}
		return wrap("promote address", q.PromoteOldestAddress(ctx, userID))
	})
}

// SetDefaultAddress makes the address id the user's one default. The old default is cleared first
// (the unique index allows one), and a missing id rolls that back.
func (r *Profile) SetDefaultAddress(ctx context.Context, userID, id string) (out model.Address, err error) {
	err = r.tx(ctx, userID, func(q *sqlcdb.Queries) error {
		if err := q.ClearDefaultAddress(ctx, userID); err != nil {
			return fmt.Errorf("clear default address: %w", err)
		}
		row, err := q.SetDefaultAddress(ctx, sqlcdb.SetDefaultAddressParams{ID: id, UserID: userID})
		out = toAddress(sqlcdb.InsertAddressRow(row))
		return wrap("set default address", notFound(err))
	})
	return out, err
}

// SetPrefs upserts the given topics and returns the stored ones.
func (r *Profile) SetPrefs(ctx context.Context, userID string, prefs []model.NotificationPref) (out []model.NotificationPref, err error) {
	err = r.tx(ctx, userID, func(q *sqlcdb.Queries) error {
		for _, p := range prefs {
			if err := q.UpsertNotificationPref(ctx, sqlcdb.UpsertNotificationPrefParams{UserID: userID, Topic: p.Topic, Enabled: p.Enabled}); err != nil {
				return fmt.Errorf("upsert notification preference: %w", err)
			}
		}
		rows, err := q.ListNotificationPrefs(ctx, userID)
		if err != nil {
			return fmt.Errorf("list notification preferences: %w", err)
		}
		out = make([]model.NotificationPref, len(rows))
		for i, x := range rows {
			out[i] = model.NotificationPref{Topic: x.Topic, Enabled: x.Enabled}
		}
		return nil
	})
	return out, err
}

// Provinces returns the provinces in force.
func (r *Profile) Provinces(ctx context.Context) ([]model.Division, error) {
	rows, err := r.q.ListProvinces(ctx)
	if err != nil {
		return nil, fmt.Errorf("list provinces: %w", err)
	}
	out := make([]model.Division, len(rows))
	for i, x := range rows {
		out[i] = model.Division{Code: x.Code, Name: x.Name}
	}
	return out, nil
}

// Wards returns the wards in force of a province.
func (r *Profile) Wards(ctx context.Context, province string) ([]model.Division, error) {
	rows, err := r.q.ListWards(ctx, province)
	if err != nil {
		return nil, fmt.Errorf("list wards: %w", err)
	}
	out := make([]model.Division, len(rows))
	for i, x := range rows {
		out[i] = model.Division{Code: x.Code, Name: x.Name}
	}
	return out, nil
}

// NotificationContact returns the phone of an ACTIVE account and whether it wants ORDER messages (on unless turned off);
// model.ErrNotFound for any other account.
func (r *Profile) NotificationContact(ctx context.Context, userID string) (string, bool, error) {
	c, err := r.q.NotificationContact(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, model.ErrNotFound
	}
	if err != nil {
		return "", false, fmt.Errorf("notification contact: %w", err)
	}
	return c.Phone, c.OrderEnabled, nil
}

// CheckoutAddress returns the user's address with its division names; another user's address, a
// missing one and one of an account that is not ACTIVE alike are model.ErrNotFound.
func (r *Profile) CheckoutAddress(ctx context.Context, userID, id string) (model.CheckoutAddress, error) {
	a, err := r.q.GetCheckoutAddress(ctx, sqlcdb.GetCheckoutAddressParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.CheckoutAddress{}, model.ErrNotFound
	}
	if err != nil {
		return model.CheckoutAddress{}, fmt.Errorf("get checkout address: %w", err)
	}
	return model.CheckoutAddress{
		Address:      model.Address{ID: a.ID, RecipientName: a.RecipientName, Phone: a.PhoneE164, ProvinceCode: a.ProvinceCode, WardCode: a.WardCode, StreetLine: a.StreetLine},
		ProvinceName: a.ProvinceName, WardName: a.WardName,
	}, nil
}
