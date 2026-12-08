package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

// profEnv is a real Postgres (as user_app) with a small, synthetic division list:
// P1 has wards W1 and WX (WX ended), P2 has W2, PX ended with its ward WY.
type profEnv struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *service.Profile
}

var ctx = context.Background()

func newProfEnv(t *testing.T) *profEnv {
	t.Helper()
	pool, err := postgres.Open(ctx, testdb.Start(t, initScript), postgres.Options{MaxConns: 32})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	e := &profEnv{t: t, pool: pool}
	e.svc = service.NewProfile(repository.NewProfile(pool), func() time.Time { return time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC) })
	e.exec(`INSERT INTO admin_divisions (code, name, level, parent_code, effective_from, effective_to) VALUES
	  ('P1','Hà Nội','PROVINCE',NULL,'2025-07-01',NULL), ('P2','Hồ Chí Minh','PROVINCE',NULL,'2025-07-01',NULL),
	  ('PX','Cũ','PROVINCE',NULL,'2020-01-01','2025-06-30'),
	  ('W1','Phường B','WARD','P1','2025-07-01',NULL), ('W0','Phường A','WARD','P1','2025-07-01',NULL),
	  ('WX','Phường hết hạn','WARD','P1','2020-01-01','2025-06-30'),
	  ('W2','Phường C','WARD','P2','2025-07-01',NULL), ('WY','Phường của tỉnh cũ','WARD','PX','2020-01-01',NULL)`)
	return e
}

func (e *profEnv) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(ctx, sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

// user inserts an account in the given status (DELETED is scrubbed, as the CHECKs demand) and returns its id.
// An ACTIVE one has granted CHILD_DATA, so the tests of children need not say so; bare has no consent at all.
func (e *profEnv) user(status string) string {
	e.t.Helper()
	id := e.bare(status)
	if status == "ACTIVE" {
		e.exec(`INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source) VALUES ($1, $2, 'CHILD_DATA', true, $3, 'WEB')`, uuid.Must(uuid.NewV7()).String(), id, model.PolicyVersion)
	}
	return id
}

func (e *profEnv) bare(status string) string {
	e.t.Helper()
	id, _ := uuid.NewV7()
	switch status {
	case "DELETED":
		e.exec(`INSERT INTO users (id, status, deleted_at) VALUES ($1, 'DELETED', now())`, id.String())
	default:
		e.exec(`INSERT INTO users (id, phone_e164, status) VALUES ($1, $2, $3)`, id.String(), fmt.Sprintf("+8491234%04d", seq.Add(1)%10000), status)
	}
	return id.String()
}

func (e *profEnv) addr(u, ward string) model.Address {
	e.t.Helper()
	prov := map[string]string{"W1": "P1", "W0": "P1", "W2": "P2"}[ward]
	a, err := e.svc.AddAddress(ctx, u, model.Address{Label: "Nhà", RecipientName: "Mẹ Bé", Phone: "0912345678", ProvinceCode: prov, WardCode: ward, StreetLine: "18 Trần Duy Hưng"})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *profEnv) child(u string) model.Child {
	e.t.Helper()
	c, err := e.svc.AddChild(ctx, u, model.Child{Nickname: "Bé Sóc", BirthMonth: "2026-03", Gender: "FEMALE"})
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *profEnv) profile(u string) model.Profile {
	e.t.Helper()
	p, err := e.svc.Get(ctx, u)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func TestProfile(t *testing.T) {
	e := newProfEnv(t)
	for name, f := range map[string]func(*testing.T, *profEnv){
		"another user's rows are not found, exactly like missing ones": idor,
		"the first address is the default and there is only ever one":  defaults,
		"a ward must be a current ward of the province":                wards,
		"limits hold, also under concurrency":                          limits,
		"input boundaries":                                             boundaries,
		"an account that is not active writes and reads nothing":       inactive,
		"a deletion in flight wins the race against a write":           deletionRace,
		"the phone is masked and the preferences have defaults":        phoneAndPrefs,
		"reference data lists only what is in force":                   reference,
		"a checkout address carries the division names, for its owner": checkoutAddress,
		"the profile says whether the account holds a staff role":      staffHint,
	} {
		t.Run(name, func(t *testing.T) { e := &profEnv{t: t, pool: e.pool, svc: e.svc}; f(t, e) })
	}
}

func staffHint(t *testing.T, e *profEnv) {
	shopper, staff := e.user("ACTIVE"), e.user("ACTIVE")
	e.exec(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, 'SUPPORT', $1)`, staff)
	if e.profile(shopper).IsStaff || !e.profile(staff).IsStaff {
		t.Errorf("IsStaff: shopper %v, staff %v; want false, true", e.profile(shopper).IsStaff, e.profile(staff).IsStaff)
	}
}

func idor(t *testing.T, e *profEnv) {
	a, b := e.user("ACTIVE"), e.user("ACTIVE")
	child, addr := e.child(a), e.addr(a, "W1")
	missing := uuid.NewString()
	for name, op := range map[string]func(owner, id string) error{
		"UpdateChild": func(u, id string) error {
			_, err := e.svc.UpdateChild(ctx, u, model.Child{ID: id, Nickname: "Hacked", BirthMonth: "2026-01", Gender: ""})
			return err
		},
		"RemoveChild": func(u, id string) error { return e.svc.RemoveChild(ctx, u, id) },
		"UpdateAddress": func(u, id string) error {
			_, err := e.svc.UpdateAddress(ctx, u, model.Address{ID: id, Label: "Hacked", RecipientName: "X", Phone: "0912345678", ProvinceCode: "P1", WardCode: "W1", StreetLine: "x"})
			return err
		},
		"RemoveAddress": func(u, id string) error { return e.svc.RemoveAddress(ctx, u, id) },
		"SetDefaultAddress": func(u, id string) error {
			_, err := e.svc.SetDefaultAddress(ctx, u, id)
			return err
		},
	} {
		id := child.ID
		if strings.Contains(name, "Address") {
			id = addr.ID
		}
		theirs, nothing := op(b, id), op(b, missing)
		if !errors.Is(theirs, model.ErrNotFound) || !errors.Is(nothing, model.ErrNotFound) || theirs.Error() != nothing.Error() {
			t.Errorf("%s: another user's id gives %v, a missing id %v: want the same NotFound", name, theirs, nothing)
		}
	}
	if got := e.profile(a); len(got.Children) != 1 || got.Children[0] != child || len(got.Addresses) != 1 || got.Addresses[0] != addr {
		t.Errorf("a's data changed under b's attempts: %+v", got)
	}
	if got := e.profile(b); len(got.Children)+len(got.Addresses) != 0 {
		t.Errorf("b sees a's data: %+v", got)
	}
}

func defaults(t *testing.T, e *profEnv) {
	u := e.user("ACTIVE")
	first, second, third := e.addr(u, "W1"), e.addr(u, "W0"), e.addr(u, "W2")
	if !first.IsDefault || second.IsDefault || third.IsDefault {
		t.Fatalf("auto default: %v %v %v", first.IsDefault, second.IsDefault, third.IsDefault)
	}
	only := func(want string) {
		t.Helper()
		var got []string
		for _, a := range e.profile(u).Addresses {
			if a.IsDefault {
				got = append(got, a.ID)
			}
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("defaults = %v, want exactly %s", got, want)
		}
	}
	if _, err := e.svc.SetDefaultAddress(ctx, u, second.ID); err != nil {
		t.Fatal(err)
	}
	only(second.ID)
	if _, err := e.svc.SetDefaultAddress(ctx, u, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	only(second.ID) // the failed call rolled its clearing back
	if err := e.svc.RemoveAddress(ctx, u, second.ID); err != nil {
		t.Fatal(err)
	}
	only(first.ID) // the oldest remaining one takes over
	_ = e.svc.RemoveAddress(ctx, u, first.ID)
	_ = e.svc.RemoveAddress(ctx, u, third.ID)
	if n := len(e.profile(u).Addresses); n != 0 {
		t.Errorf("%d addresses left", n)
	}
	// the one default is also the database's rule, not only the code's
	v := e.addr(u, "W1")
	_, err := e.pool.Exec(ctx, `INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line, is_default)
	  VALUES ($1,$2,'x','x','+84912345678','P1','W1','x',true)`, uuid.NewString(), u)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" || !v.IsDefault {
		t.Errorf("a second default: %v", err)
	}
}

func wards(t *testing.T, e *profEnv) {
	u := e.user("ACTIVE")
	for name, tc := range map[string][2]string{
		"a ward of another province": {"P1", "W2"}, "an ended ward": {"P1", "WX"}, "an ended province": {"PX", "WY"},
		"an unknown ward": {"P1", "nope"}, "a ward given as province": {"W1", "W1"}, "a province given as ward": {"P1", "P1"},
	} {
		if _, err := e.svc.AddAddress(ctx, u, model.Address{Label: "Nhà", RecipientName: "Mẹ", Phone: "0912345678", ProvinceCode: tc[0], WardCode: tc[1], StreetLine: "1 A"}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
	a := e.addr(u, "W1")
	if _, err := e.svc.UpdateAddress(ctx, u, model.Address{ID: a.ID, Label: "Nhà", RecipientName: "Mẹ", Phone: "0912345678", ProvinceCode: "P1", WardCode: "W2", StreetLine: "1 A"}); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("update to another province's ward: %v", err)
	}
	if n := len(e.profile(u).Addresses); n != 1 {
		t.Errorf("%d addresses, a refused one was stored", n)
	}
	// the foreign key is the backstop when the code is bypassed
	_, err := e.pool.Exec(ctx, `INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line)
	  VALUES ($1,$2,'x','x','+84912345678','P1','W2','x')`, uuid.NewString(), u)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23503" {
		t.Errorf("direct insert of a mismatched ward: %v", err)
	}
}

func limits(t *testing.T, e *profEnv) {
	u := e.user("ACTIVE")
	for i := 0; i < model.MaxAddresses; i++ {
		e.addr(u, "W1")
	}
	if _, err := e.svc.AddAddress(ctx, u, model.Address{Label: "Nhà", RecipientName: "Mẹ", Phone: "0912345678", ProvinceCode: "P1", WardCode: "W1", StreetLine: "1 A"}); !errors.Is(err, model.ErrLimitReached) {
		t.Errorf("21st address: %v", err)
	}
	for i := 0; i < model.MaxChildren; i++ {
		e.child(u)
	}
	if _, err := e.svc.AddChild(ctx, u, model.Child{Nickname: "Bé", BirthMonth: "2026-03", Gender: ""}); !errors.Is(err, model.ErrLimitReached) {
		t.Errorf("11th child: %v", err)
	}
	// concurrent adds cannot pass the limit: the user row lock serialises them
	v := e.user("ACTIVE")
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.svc.AddAddress(ctx, v, model.Address{Label: "Nhà", RecipientName: "Mẹ", Phone: "0912345678", ProvinceCode: "P1", WardCode: "W1", StreetLine: "1 A"})
			if err != nil && !errors.Is(err, model.ErrLimitReached) {
				t.Error(err)
			}
			mu.Lock()
			if err == nil {
				ok++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if n := len(e.profile(v).Addresses); ok != model.MaxAddresses || n != model.MaxAddresses {
		t.Errorf("30 concurrent adds: %d succeeded, %d stored, want %d", ok, n, model.MaxAddresses)
	}
}

func boundaries(t *testing.T, e *profEnv) {
	u := e.user("ACTIVE")
	rep := strings.Repeat
	child := func(nick, month, gender string) error {
		_, err := e.svc.AddChild(ctx, u, model.Child{Nickname: nick, BirthMonth: month, Gender: gender})
		return err
	}
	addr := func(label, name, phone, prov, ward, street string) error {
		_, err := e.svc.AddAddress(ctx, u, model.Address{Label: label, RecipientName: name, Phone: phone, ProvinceCode: prov, WardCode: ward, StreetLine: street})
		return err
	}
	// clock: 2026-10-21 in Vietnam
	for name, tc := range map[string]struct {
		err  error
		good bool
	}{
		"nickname 40 chars":           {child(rep("a", 40), "2026-03", ""), true},
		"nickname 40 multibyte chars": {child(rep("ê", 40), "2026-03", "MALE"), true},
		"nickname 41 chars":           {child(rep("a", 41), "2026-03", ""), false},
		"nickname empty":              {child("", "2026-03", ""), false},
		"nickname blank":              {child("   ", "2026-03", ""), false},
		"nickname with NUL":           {child("a\x00b", "2026-03", ""), false},
		"nickname with a newline":     {child("a\nb", "2026-03", ""), false},
		"nickname invalid UTF-8":      {child("a\xffb", "2026-03", ""), false},
		"nickname bidi override":      {child("a\u202eb", "2026-03", ""), false},
		"nickname zero-width space":   {child("a\u200bb", "2026-03", ""), false},
		"recipient zero-width":        {addr("l", "m\ufeffn", "0912345678", "P1", "W1", "s"), false},
		"street bidi override":        {addr("l", "m", "0912345678", "P1", "W1", "s\u202et"), false},
		"the current month":           {child("a", "2026-10", ""), true},
		"next month":                  {child("a", "2026-11", ""), false},
		"18 years back":               {child("a", "2008-10", ""), true},
		"over 18 years back":          {child("a", "2008-09", ""), false},
		"a full date":                 {child("a", "2026-03-01", ""), false},
		"month without zero":          {child("a", "2026-3", ""), false},
		"not a date":                  {child("a", "x", ""), false},
		"gender lower case":           {child("a", "2026-03", "female"), false},
		"gender other":                {child("a", "2026-03", "OTHER"), false},
		"label 40":                    {addr(rep("a", 40), "m", "0912345678", "P1", "W1", "s"), true},
		"label 41":                    {addr(rep("a", 41), "m", "0912345678", "P1", "W1", "s"), false},
		"recipient 100":               {addr("l", rep("a", 100), "0912345678", "P1", "W1", "s"), true},
		"recipient 101":               {addr("l", rep("a", 101), "0912345678", "P1", "W1", "s"), false},
		"street 200":                  {addr("l", "m", "0912345678", "P1", "W1", rep("a", 200)), true},
		"street 201":                  {addr("l", "m", "0912345678", "P1", "W1", rep("a", 201)), false},
		"street empty":                {addr("l", "m", "0912345678", "P1", "W1", ""), false},
		"phone +84":                   {addr("l", "m", "+84912345678", "P1", "W1", "s"), true},
		"phone abroad":                {addr("l", "m", "+14155550123", "P1", "W1", "s"), false},
		"phone empty":                 {addr("l", "m", "", "P1", "W1", "s"), false},
		"province empty":              {addr("l", "m", "0912345678", "", "W1", "s"), false},
	} {
		if (tc.err == nil) != tc.good || tc.err != nil && !errors.Is(tc.err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v, want good=%v", name, tc.err, tc.good)
		}
	}
	for _, a := range e.profile(u).Addresses {
		if a.Phone != "+84912345678" {
			t.Errorf("phone stored as %q, want +84912345678", a.Phone)
		}
	}
	months := map[string]bool{}
	for _, c := range e.profile(u).Children {
		months[c.BirthMonth] = true
	}
	if !months["2026-03"] || !months["2008-10"] || !months["2026-10"] || len(months) != 3 { // stored as the first of the month, shown as YYYY-MM
		t.Errorf("birth months %v", months)
	}
	for _, bad := range []string{"", "x", "not-a-uuid", strings.ToUpper(uuid.NewString()) + " "} {
		if err := e.svc.RemoveChild(ctx, u, bad); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("RemoveChild(%q): %v", bad, err)
		}
		if _, err := e.svc.UpdateChild(ctx, u, model.Child{ID: bad, Nickname: "a", BirthMonth: "2026-03", Gender: ""}); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("UpdateChild(%q): %v", bad, err)
		}
	}
}

func inactive(t *testing.T, e *profEnv) {
	for _, status := range []string{"LOCKED", "DELETED"} {
		u := e.user(status)
		ops := map[string]func() error{
			"Get": func() error { _, err := e.svc.Get(ctx, u); return err },
			"AddChild": func() error {
				_, err := e.svc.AddChild(ctx, u, model.Child{Nickname: "a", BirthMonth: "2026-03", Gender: ""})
				return err
			},
			"UpdateChild": func() error {
				_, err := e.svc.UpdateChild(ctx, u, model.Child{ID: uuid.NewString(), Nickname: "a", BirthMonth: "2026-03", Gender: ""})
				return err
			},
			"RemoveChild": func() error { return e.svc.RemoveChild(ctx, u, uuid.NewString()) },
			"AddAddress": func() error {
				_, err := e.svc.AddAddress(ctx, u, model.Address{Label: "l", RecipientName: "m", Phone: "0912345678", ProvinceCode: "P1", WardCode: "W1", StreetLine: "s"})
				return err
			},
			"UpdateAddress": func() error {
				_, err := e.svc.UpdateAddress(ctx, u, model.Address{ID: uuid.NewString(), Label: "l", RecipientName: "m", Phone: "0912345678", ProvinceCode: "P1", WardCode: "W1", StreetLine: "s"})
				return err
			},
			"RemoveAddress": func() error { return e.svc.RemoveAddress(ctx, u, uuid.NewString()) },
			"SetDefault": func() error {
				_, err := e.svc.SetDefaultAddress(ctx, u, uuid.NewString())
				return err
			},
			"SetPrefs": func() error {
				_, err := e.svc.SetPrefs(ctx, u, []model.NotificationPref{{Topic: "PROMO", Enabled: true}})
				return err
			},
		}
		for name, op := range ops {
			if err := op(); !errors.Is(err, model.ErrUnauthenticated) {
				t.Errorf("%s as %s: %v, want Unauthenticated", name, status, err)
			}
		}
		var n int
		_ = e.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM children WHERE user_id=$1) + (SELECT count(*) FROM addresses WHERE user_id=$1) + (SELECT count(*) FROM notification_preferences WHERE user_id=$1)`, u).Scan(&n)
		if n != 0 {
			t.Errorf("%s: %d rows were written", status, n)
		}
	}
	if _, err := e.svc.Get(ctx, uuid.NewString()); !errors.Is(err, model.ErrUnauthenticated) { // no such user: the same answer
		t.Errorf("unknown user: %v", err)
	}
}

// A deletion that has taken the user row but not committed makes a concurrent write wait, and
// the write then finds the account gone: nothing is re-created for a deleted user.
func deletionRace(t *testing.T, e *profEnv) {
	u := e.user("ACTIVE")
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE users SET status='DELETED', deleted_at=now(), phone_e164=NULL WHERE id=$1`, u); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.svc.AddChild(ctx, u, model.Child{Nickname: "Bé", BirthMonth: "2026-03", Gender: ""})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the write did not wait for the deletion: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, model.ErrUnauthenticated) {
		t.Errorf("write after the deletion: %v", err)
	}
	var n int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM children WHERE user_id=$1`, u).Scan(&n)
	if n != 0 {
		t.Errorf("%d children re-created for a deleted user", n)
	}
}

func phoneAndPrefs(t *testing.T, e *profEnv) {
	u, other := e.user("ACTIVE"), e.user("ACTIVE")
	e.exec(`UPDATE users SET phone_e164='+84912345678' WHERE id=$1`, u)
	p := e.profile(u)
	if p.MaskedPhone != "+84 9** *** 678" || strings.Contains(p.MaskedPhone, "12345") {
		t.Errorf("masked phone %q", p.MaskedPhone)
	}
	for in, want := range map[string]string{"": "***", "0912345678": "***", "+8491234": "***", "+84901234567": "+84 9** *** 567"} {
		if got := service.MaskPhone(in); got != want {
			t.Errorf("MaskPhone(%q) = %q, want %q", in, got, want)
		}
	}
	want := []model.NotificationPref{{Topic: "ORDER", Enabled: true}, {Topic: "TIP", Enabled: true}, {Topic: "PROMO", Enabled: false}}
	if fmt.Sprint(p.Prefs) != fmt.Sprint(want) {
		t.Errorf("default preferences %v", p.Prefs)
	}
	got, err := e.svc.SetPrefs(ctx, u, []model.NotificationPref{{Topic: "PROMO", Enabled: true}, {Topic: "ORDER", Enabled: false}})
	want[0].Enabled, want[2].Enabled = false, true
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("after the update: %v, %v", got, err)
	}
	if fmt.Sprint(e.profile(other).Prefs[0]) != "{ORDER true}" {
		t.Error("another user's preferences changed")
	}
	for name, in := range map[string][]model.NotificationPref{
		"none": nil, "unknown": {{Topic: "SPAM"}}, "twice": {{Topic: "TIP"}, {Topic: "TIP", Enabled: true}}, "lower case": {{Topic: "tip"}},
	} {
		if _, err := e.svc.SetPrefs(ctx, u, in); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func reference(t *testing.T, e *profEnv) {
	ps, err := e.svc.Provinces(ctx)
	if err != nil || fmt.Sprint(ps) != "[{P1 Hà Nội} {P2 Hồ Chí Minh}]" {
		t.Errorf("provinces %v, %v", ps, err)
	}
	ws, err := e.svc.Wards(ctx, "P1")
	if err != nil || fmt.Sprint(ws) != "[{W0 Phường A} {W1 Phường B}]" { // WX ended; by name
		t.Errorf("wards %v, %v", ws, err)
	}
	for _, bad := range []string{"nope", "", "PX", "W1"} {
		if ws, err := e.svc.Wards(ctx, bad); err != nil || len(ws) != 0 {
			t.Errorf("wards of %q: %v, %v", bad, ws, err)
		}
	}
}

func checkoutAddress(t *testing.T, e *profEnv) {
	owner, other, gone := e.user("ACTIVE"), e.user("ACTIVE"), e.user("ACTIVE")
	a, held := e.addr(owner, "W1"), e.addr(gone, "W1")
	e.exec(`UPDATE users SET status = 'LOCKED' WHERE id = $1`, gone)
	got, err := e.svc.CheckoutAddress(ctx, owner, a.ID)
	if err != nil || got.ProvinceName != "Hà Nội" || got.WardName != "Phường B" || got.Phone != "+84912345678" || got.StreetLine != "18 Trần Duy Hưng" {
		t.Errorf("owner: %+v, %v", got, err)
	}
	for name, c := range map[string][2]string{"another user's": {other, a.ID}, "an inactive account's": {gone, held.ID}, "a malformed id": {owner, "x"}, "a missing one": {owner, uuid.NewString()}} {
		if _, err := e.svc.CheckoutAddress(ctx, c[0], c[1]); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: %v, want not found", name, err)
		}
	}
}

// notification gets the phone of an ACTIVE account and whether it wants ORDER messages: on unless the account turned them
// off; a locked, a deleted or an unknown account is NOT_FOUND, with no phone anywhere in the error.
func TestNotificationContactIsOnlyForAnActiveAccountAndORDERIsOnByDefault(t *testing.T) {
	e := newProfEnv(t)
	repo := repository.NewProfile(e.pool)
	id := e.user("ACTIVE")
	phone, on, err := repo.NotificationContact(ctx, id)
	if err != nil || !on || !strings.HasPrefix(phone, "+") {
		t.Fatalf("%q %v %v: want a phone and ORDER on", phone, on, err)
	}
	e.exec(`INSERT INTO notification_preferences (user_id, topic, enabled) VALUES ($1, 'ORDER', false)`, id)
	if _, on, err := repo.NotificationContact(ctx, id); err != nil || on {
		t.Errorf("ORDER turned off: %v %v", on, err)
	}
	for name, uid := range map[string]string{"locked": e.user("LOCKED"), "deleted": e.user("DELETED"), "unknown": uuid.NewString()} {
		p, _, err := repo.NotificationContact(ctx, uid)
		if !errors.Is(err, model.ErrNotFound) || p != "" || (err != nil && strings.Contains(err.Error(), "+")) {
			t.Errorf("%s: %q, %v, want NOT_FOUND with no phone", name, p, err)
		}
	}
}
