package service_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

const current = model.PolicyVersion

// consentEnv is a real Postgres as user_app, plus a switch (set through the owner role) that makes
// every outbox insert fail, to see what a failure after the consent row leaves behind.
type consentEnv struct {
	*profEnv
	users  *repository.Users
	owner  *pgx.Conn
	failOn func(bool)
	// failChildren makes deleting a child fail
	failChildren func(bool)
}

func newConsentEnv(t *testing.T) *consentEnv {
	t.Helper()
	url := testdb.Start(t, initScript)
	pool, err := postgres.Open(ctx, url, postgres.Options{MaxConns: 32})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	e := &consentEnv{profEnv: &profEnv{t: t, pool: pool}, users: repository.NewUsers(pool)}
	e.svc = service.NewProfile(repository.NewProfile(pool), func() time.Time { return time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC) })

	secret, err := url.Read() // the throwaway container's own role, never a real credential
	if err != nil {
		t.Fatal(err)
	}
	e.owner, err = pgx.Connect(ctx, strings.Replace(secret.Reveal(), "user_app", "user_migrator", 1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.owner.Close(ctx) })
	for _, q := range []string{
		`CREATE TABLE outbox_fail (x int)`,
		`CREATE FUNCTION outbox_fail() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$
		 BEGIN IF EXISTS (SELECT 1 FROM outbox_fail) THEN RAISE EXCEPTION 'outbox is down'; END IF; RETURN NEW; END $$`,
		`CREATE TRIGGER outbox_fail BEFORE INSERT ON outbox FOR EACH ROW EXECUTE FUNCTION outbox_fail()`,
		// The same for a child delete: it runs after the outbox row is appended when CHILD_DATA is withdrawn.
		`CREATE TABLE children_fail (x int)`,
		`CREATE FUNCTION children_fail() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$
		 BEGIN IF EXISTS (SELECT 1 FROM children_fail) THEN RAISE EXCEPTION 'children are locked'; END IF; RETURN OLD; END $$`,
		`CREATE TRIGGER children_fail BEFORE DELETE ON children FOR EACH ROW EXECUTE FUNCTION children_fail()`,
	} {
		if _, err := e.owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	e.failOn = func(on bool) {
		q := `DELETE FROM outbox_fail`
		if on {
			q = `INSERT INTO outbox_fail VALUES (1)`
		}
		if _, err := e.owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	e.failChildren = func(on bool) {
		q := `DELETE FROM children_fail`
		if on {
			q = `INSERT INTO children_fail VALUES (1)`
		}
		if _, err := e.owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

type consentRow struct {
	ID, Purpose, Version, Source string
	Granted                      bool
	At                           time.Time
}

func (e *consentEnv) rows(u string) []consentRow {
	e.t.Helper()
	rs, err := e.pool.Query(ctx, `SELECT id::text, purpose, granted, policy_version, source, created_at FROM user_consents WHERE user_id = $1 ORDER BY created_at, id`, u)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rs.Close()
	var out []consentRow
	for rs.Next() {
		var r consentRow
		if err := rs.Scan(&r.ID, &r.Purpose, &r.Granted, &r.Version, &r.Source, &r.At); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

type outboxRow struct {
	ID, Type, Aggregate string
	Msg                 *eventsv1.ConsentChanged
}

func (e *consentEnv) events(u string) []outboxRow {
	e.t.Helper()
	rs, err := e.pool.Query(ctx, `SELECT id::text, event_type, aggregate_type, payload FROM outbox WHERE aggregate_id = $1 AND event_type = 'consent.changed' ORDER BY id`, u)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rs.Close()
	var out []outboxRow
	for rs.Next() {
		var r outboxRow
		var payload []byte
		if err := rs.Scan(&r.ID, &r.Type, &r.Aggregate, &payload); err != nil {
			e.t.Fatal(err)
		}
		r.Msg = new(eventsv1.ConsentChanged)
		if err := proto.Unmarshal(payload, r.Msg); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func (e *consentEnv) count(u string) (consents, events int) {
	return len(e.rows(u)), len(e.events(u))
}

func (e *consentEnv) set(u, purpose string, granted bool) (model.SetConsentResult, error) {
	return e.svc.SetConsent(ctx, u, purpose, granted, current)
}

func (e *consentEnv) signIn(phone string) (model.User, bool, error) {
	return e.users.FindOrCreate(ctx, uuid.Must(uuid.NewV7()).String(), phone, current, &model.NewAccount{})
}

func TestConsent(t *testing.T) {
	e := newConsentEnv(t)
	for name, f := range map[string]func(*testing.T, *consentEnv){
		"a new account gets its terms and its event in one go":            termsForNewAccount,
		"signing in again records terms only when the version moved":      termsOnlyWhenTheVersionMoved,
		"a locked account records nothing":                                termsLocked,
		"parallel first sign-ins make one account and one terms row":      termsParallel,
		"a failure after the consent row leaves nothing at sign-in":       termsAtomic,
		"setting a consent: grant, repeat, withdraw":                      setConsent,
		"a consent is refused for another policy version or purpose":      setConsentRefusals,
		"nothing is granted until the shopper says so":                    nothingPreTicked,
		"a failure after the consent row leaves nothing at set":           setAtomic,
		"a failure after the outbox row leaves nothing either":            setAtomicAfterTheEvent,
		"the newest row wins by created_at then id":                       newestWins,
		"concurrent answers are ordered by the commit, not the start":     commitOrder,
		"children need CHILD_DATA to be added or changed":                 childGate,
		"withdrawing CHILD_DATA deletes the children and says how many":   childRevoke,
		"a withdrawal racing an AddChild never leaves a child unlawfully": childRace,
	} {
		t.Run(name, func(t *testing.T) {
			f(t, &consentEnv{profEnv: &profEnv{t: t, pool: e.pool, svc: e.svc}, users: e.users, owner: e.owner, failOn: e.failOn, failChildren: e.failChildren})
		})
	}
}

func phone() string { return fmt.Sprintf("+84902%06d", seq.Add(1)%1000000) }

func termsForNewAccount(t *testing.T, e *consentEnv) {
	u, created, err := e.signIn(phone())
	if err != nil || !created || u.Status != "ACTIVE" {
		t.Fatalf("%+v %v %v", u, created, err)
	}
	rows, evs := e.rows(u.ID), e.events(u.ID)
	if len(rows) != 1 || rows[0].Purpose != "TERMS" || !rows[0].Granted || rows[0].Version != current || rows[0].Source != "WEB" {
		t.Fatalf("consent rows = %+v", rows)
	}
	if len(evs) != 1 || evs[0].Type != "consent.changed" || evs[0].Aggregate != "user" {
		t.Fatalf("outbox rows = %+v", evs)
	}
	m := evs[0].Msg
	if m.GetEventId() != evs[0].ID || m.GetUserId() != u.ID || m.GetPurpose() != eventsv1.ConsentPurpose_CONSENT_PURPOSE_TERMS || !m.GetGranted() ||
		m.GetPolicyVersion() != current || !m.GetOccurredAt().AsTime().Equal(rows[0].At.Truncate(time.Microsecond)) {
		t.Errorf("event = %v, row = %+v", m, rows[0])
	}
}

func termsOnlyWhenTheVersionMoved(t *testing.T, e *consentEnv) {
	ph := phone()
	u, _, _ := e.signIn(ph)
	if _, created, err := e.signIn(ph); err != nil || created {
		t.Fatalf("%v %v", created, err)
	}
	if c, ev := e.count(u.ID); c != 1 || ev != 1 {
		t.Errorf("same version again: %d consent rows and %d events, want 1 and 1", c, ev)
	}
	// An account that accepted an older text: signing in is accepting the new one.
	old := e.bare("ACTIVE")
	e.exec(`INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source, created_at) VALUES ($1, $2, 'TERMS', true, '2025-01-01', 'WEB', now() - interval '1 day')`, uuid.NewString(), old)
	e.exec(`UPDATE users SET phone_e164 = $2 WHERE id = $1`, old, phone())
	var p string
	if err := e.pool.QueryRow(ctx, `SELECT phone_e164 FROM users WHERE id = $1`, old).Scan(&p); err != nil {
		t.Fatal(err)
	}
	if got, created, err := e.users.FindOrCreate(ctx, uuid.NewString(), p, current, &model.NewAccount{}); err != nil || created || got.ID != old {
		t.Fatalf("%+v %v %v", got, created, err)
	}
	rows := e.rows(old)
	if len(rows) != 2 || rows[1].Version != current || len(e.events(old)) != 1 {
		t.Fatalf("rows = %+v, events = %d", rows, len(e.events(old)))
	}
	if _, _, err := e.users.FindOrCreate(ctx, uuid.NewString(), p, current, &model.NewAccount{}); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.count(old); c != 2 {
		t.Errorf("a second sign-in at the new version wrote another row: %d", c)
	}
}

func termsLocked(t *testing.T, e *consentEnv) {
	locked := e.bare("LOCKED")
	var p string
	if err := e.pool.QueryRow(ctx, `SELECT phone_e164 FROM users WHERE id = $1`, locked).Scan(&p); err != nil {
		t.Fatal(err)
	}
	if u, _, err := e.users.FindOrCreate(ctx, uuid.NewString(), p, current, &model.NewAccount{}); err != nil || u.Status != "LOCKED" {
		t.Fatalf("%+v %v", u, err)
	}
	if c, ev := e.count(locked); c != 0 || ev != 0 {
		t.Errorf("a locked account got %d consent rows and %d events", c, ev)
	}
}

func termsParallel(t *testing.T, e *consentEnv) {
	ph := phone()
	const n = 12
	got := make([]model.User, n)
	made := make([]bool, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { got[i], made[i], errs[i] = e.signIn(ph) })
	}
	wg.Wait()
	news := 0
	for i := range n {
		if errs[i] != nil || got[i].ID != got[0].ID {
			t.Fatalf("sign-in %d: %+v %v", i, got[i], errs[i])
		}
		if made[i] {
			news++
		}
	}
	if c, ev := e.count(got[0].ID); news != 1 || c != 1 || ev != 1 {
		t.Errorf("%d new, %d consent rows, %d events; want 1 each", news, c, ev)
	}
}

func termsAtomic(t *testing.T, e *consentEnv) {
	e.failOn(true)
	defer e.failOn(false)
	ph := phone()
	if _, _, err := e.signIn(ph); err == nil {
		t.Fatal("sign-in succeeded with the outbox down")
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE phone_e164 = $1`, ph).Scan(&n); err != nil || n != 0 {
		t.Errorf("the account outlived its failed sign-in: %d %v", n, err)
	}
}

func setConsent(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	got, err := e.set(u, "MARKETING", true)
	if err != nil || !got.Consent.Granted || got.Consent.PolicyVersion != current || got.Consent.UpdatedAt.IsZero() || got.ChildrenDeleted != 0 {
		t.Fatalf("grant = %+v %v", got, err)
	}
	if c, ev := e.count(u); c != 1 || ev != 1 {
		t.Fatalf("after the grant: %d rows, %d events", c, ev)
	}
	// The same answer again changes nothing, and says what is in force.
	again, err := e.set(u, "MARKETING", true)
	if err != nil || !again.Consent.UpdatedAt.Equal(got.Consent.UpdatedAt) {
		t.Fatalf("repeat = %+v %v", again, err)
	}
	if c, ev := e.count(u); c != 1 || ev != 1 {
		t.Errorf("a repeated answer wrote: %d rows, %d events", c, ev)
	}
	if _, err := e.set(u, "MARKETING", false); err != nil {
		t.Fatal(err)
	}
	rows, evs := e.rows(u), e.events(u)
	if len(rows) != 2 || rows[1].Granted || rows[1].Purpose != "MARKETING" || rows[1].Source != "WEB" || len(evs) != 2 {
		t.Fatalf("rows = %+v, events = %d", rows, len(evs))
	}
	for _, ev := range evs {
		m := ev.Msg
		var r consentRow
		for _, x := range rows {
			if m.GetOccurredAt().AsTime().Equal(x.At.Truncate(time.Microsecond)) {
				r = x
			}
		}
		if m.GetEventId() != ev.ID || m.GetUserId() != u || m.GetPurpose() != eventsv1.ConsentPurpose_CONSENT_PURPOSE_MARKETING || m.GetGranted() != r.Granted || m.GetPolicyVersion() != current || r.ID == "" {
			t.Errorf("event %+v does not match any row %+v", m, rows)
		}
	}
	p := e.profile(u)
	if len(p.Consents) != 3 || p.Consents[1].Purpose != "MARKETING" || p.Consents[1].Granted {
		t.Errorf("profile consents = %+v", p.Consents)
	}
}

func setConsentRefusals(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	for name, f := range map[string]func() error{
		"an older version": func() error { _, err := e.svc.SetConsent(ctx, u, "MARKETING", true, "2025-01-01"); return err },
		"no version":       func() error { _, err := e.svc.SetConsent(ctx, u, "MARKETING", true, ""); return err },
	} {
		if err := f(); !errors.Is(err, model.ErrPolicyOutdated) {
			t.Errorf("%s: %v, want policy outdated", name, err)
		}
	}
	for _, purpose := range []string{"TERMS", "", "ORDER", "marketing"} {
		if _, err := e.set(u, purpose, true); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("purpose %q: %v, want invalid argument", purpose, err)
		}
	}
	if _, err := e.set(e.bare("LOCKED"), "MARKETING", true); !errors.Is(err, model.ErrUnauthenticated) {
		t.Errorf("a locked account: %v", err)
	}
	if c, ev := e.count(u); c != 0 || ev != 0 {
		t.Errorf("a refused call wrote %d rows and %d events", c, ev)
	}
}

func nothingPreTicked(t *testing.T, e *consentEnv) {
	p := e.profile(e.bare("ACTIVE"))
	if len(p.Consents) != 3 {
		t.Fatalf("consents = %+v", p.Consents)
	}
	for i, want := range model.SettablePurposes {
		if c := p.Consents[i]; c.Purpose != want || c.Granted || c.PolicyVersion != "" || !c.UpdatedAt.IsZero() {
			t.Errorf("%d: %+v is not an unanswered %s", i, c, want)
		}
	}
	// A new account (TERMS only) has no purposes ticked either, and TERMS is not listed.
	u, _, _ := e.signIn(phone())
	for _, c := range e.profile(u.ID).Consents {
		if c.Granted || c.Purpose == "TERMS" {
			t.Errorf("after sign-up: %+v", c)
		}
	}
}

func setAtomic(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	e.failOn(true)
	defer e.failOn(false)
	if _, err := e.set(u, "PERSONALIZATION", true); err == nil {
		t.Fatal("the answer was recorded with the outbox down")
	}
	if c, ev := e.count(u); c != 0 || ev != 0 {
		t.Errorf("%d rows and %d events outlived the failed call", c, ev)
	}
}

// Withdrawing CHILD_DATA appends the event first and deletes the children after: if the delete
// fails, the consent row and the event must go with it (the event is in the same transaction).
func setAtomicAfterTheEvent(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	if _, err := e.set(u, "CHILD_DATA", true); err != nil {
		t.Fatal(err)
	}
	e.child(u)
	e.failChildren(true)
	defer e.failChildren(false)
	if _, err := e.set(u, "CHILD_DATA", false); err == nil {
		t.Fatal("the withdrawal succeeded with the child delete failing")
	}
	if c, ev := e.count(u); c != 1 || ev != 1 {
		t.Errorf("%d rows and %d events, want only the grant", c, ev)
	}
	if n := len(e.profile(u).Children); n != 1 {
		t.Errorf("%d children", n)
	}
}

// Two rows with the same created_at: the one with the greater id is newer.
func newestWins(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	first, second := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	for _, r := range []struct {
		id      string
		granted bool
	}{{first, true}, {second, false}} { // the newer row last, so a missing tiebreak would pick the older one
		e.exec(`INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source, created_at) VALUES ($1, $2, 'MARKETING', $3, $4, 'WEB', '2026-10-01T00:00:00Z')`, r.id, u, r.granted, current)
	}
	if c := e.profile(u).Consents[1]; c.Granted {
		t.Errorf("the older id won: %+v", c)
	}
	// And an earlier created_at loses whatever its id.
	e.exec(`INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source, created_at) VALUES ($1, $2, 'MARKETING', true, $3, 'WEB', '2026-09-30T00:00:00Z')`, uuid.Must(uuid.NewV7()).String(), u, current)
	if c := e.profile(u).Consents[1]; c.Granted {
		t.Errorf("an older row won: %+v", c)
	}
}

// The ids are UUIDv7 taken after the user's lock, so their order is the order of the commits;
// created_at must agree with it, or the newest-row rule would pick the wrong answer.
func commitOrder(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	for round := range 60 {
		var wg sync.WaitGroup
		for i := range 2 {
			wg.Go(func() {
				time.Sleep(time.Duration(round%3*i) * time.Millisecond)
				if _, err := e.set(u, "MARKETING", i == 0 != (round%2 == 0)); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	rows := e.rows(u)
	byID := append([]consentRow(nil), rows...)
	for i := range byID { // insertion sort by id, small
		for j := i; j > 0 && byID[j].ID < byID[j-1].ID; j-- {
			byID[j], byID[j-1] = byID[j-1], byID[j]
		}
	}
	for i := 1; i < len(byID); i++ {
		if byID[i].At.Before(byID[i-1].At) {
			t.Fatalf("row %s (written later) has an earlier created_at than %s: the newest-row rule would pick the wrong answer", byID[i].ID, byID[i-1].ID)
		}
	}
	if last := byID[len(byID)-1]; e.profile(u).Consents[1].Granted != last.Granted {
		t.Errorf("the current answer is not the last one written")
	}
}

func childGate(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	kid := model.Child{Nickname: "Bé", BirthMonth: "2026-03"}
	if _, err := e.svc.AddChild(ctx, u, kid); !errors.Is(err, model.ErrConsentRequired) {
		t.Fatalf("AddChild with no consent: %v", err)
	}
	// Another purpose, or an older refusal, is not CHILD_DATA.
	if _, err := e.set(u, "PERSONALIZATION", true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AddChild(ctx, u, kid); !errors.Is(err, model.ErrConsentRequired) {
		t.Fatalf("AddChild with only PERSONALIZATION: %v", err)
	}
	if _, err := e.set(u, "CHILD_DATA", true); err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.AddChild(ctx, u, kid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateChild(ctx, u, model.Child{ID: c.ID, Nickname: "Bé Sóc", BirthMonth: "2026-03"}); err != nil {
		t.Fatal(err)
	}
	// A child that is there without consent (added before consents existed): it cannot be changed either.
	legacy := e.bare("ACTIVE")
	id := uuid.NewString()
	e.exec(`INSERT INTO children (id, user_id, nickname, birth_month) VALUES ($1, $2, 'Cũ', '2026-03-01')`, id, legacy)
	if _, err := e.svc.UpdateChild(ctx, legacy, model.Child{ID: id, Nickname: "Mới", BirthMonth: "2026-03"}); !errors.Is(err, model.ErrConsentRequired) {
		t.Errorf("UpdateChild with no consent: %v", err)
	}
}

func childRevoke(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	if _, err := e.set(u, "CHILD_DATA", true); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		e.child(u)
	}
	got, err := e.set(u, "CHILD_DATA", false)
	if err != nil || got.ChildrenDeleted != 3 || got.Consent.Granted {
		t.Fatalf("%+v %v", got, err)
	}
	if n := len(e.profile(u).Children); n != 0 {
		t.Errorf("%d children left", n)
	}
	if _, err := e.svc.AddChild(ctx, u, model.Child{Nickname: "Bé", BirthMonth: "2026-03"}); !errors.Is(err, model.ErrConsentRequired) {
		t.Errorf("AddChild after the withdrawal: %v", err)
	}
	if again, err := e.set(u, "CHILD_DATA", false); err != nil || again.ChildrenDeleted != 0 {
		t.Errorf("repeat = %+v %v", again, err)
	}
	if c, ev := e.count(u); c != 2 || ev != 2 {
		t.Errorf("%d rows and %d events, want a grant and a withdrawal", c, ev)
	}
}

func childRace(t *testing.T, e *consentEnv) {
	u := e.bare("ACTIVE")
	for round := range 40 {
		if _, err := e.set(u, "CHILD_DATA", true); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := e.set(u, "CHILD_DATA", false); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			time.Sleep(time.Duration(round%4) * 300 * time.Microsecond)
			if _, err := e.svc.AddChild(ctx, u, model.Child{Nickname: "Bé", BirthMonth: "2026-03"}); err != nil && !errors.Is(err, model.ErrConsentRequired) {
				t.Error(err)
			}
		})
		wg.Wait()
		if n := len(e.profile(u).Children); n != 0 {
			t.Fatalf("round %d: %d children after the withdrawal", round, n)
		}
	}
}
