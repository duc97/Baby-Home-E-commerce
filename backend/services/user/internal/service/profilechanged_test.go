package service_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
)

// monthsAgo is the birth month ("YYYY-MM") of a child that is n months old today.
func monthsAgo(n int) string {
	t := time.Now().UTC()
	return time.Date(t.Year(), t.Month()-time.Month(n), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
}

func profileEvents(e *consentEnv, u string) (out [][]string) {
	e.t.Helper()
	rs, err := e.pool.Query(ctx, `SELECT payload FROM outbox WHERE event_type = 'user.profile_changed' AND aggregate_type = 'user' AND aggregate_id = $1 ORDER BY id`, u)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rs.Close()
	for rs.Next() {
		var b []byte
		if err := rs.Scan(&b); err != nil {
			e.t.Fatal(err)
		}
		m := new(eventsv1.UserProfileChanged)
		if err := proto.Unmarshal(b, m); err != nil || m.UserId != u || m.EventId == "" || m.OccurredAt == nil {
			e.t.Fatalf("event %v: %v", m, err)
		}
		out = append(out, m.AgeBands)
	}
	return out
}

// Every change that may alter what user-profile.v1 says about a person writes one event with the whole current answer, empty unless both consents are held.
func TestProfileChanged(t *testing.T) {
	e := newConsentEnv(t)
	u := e.bare("ACTIVE")
	want := [][]string{}
	step := func(name string, bands []string, do func() error) {
		t.Helper()
		if err := do(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bands != nil || name != "" {
			want = append(want, bands)
		}
		if got := profileEvents(e, u); !slices.EqualFunc(got, want, slices.Equal[[]string]) {
			t.Fatalf("after %s: events %v, want %v", name, got, want)
		}
	}
	set := func(p string, g bool) func() error { return func() error { _, err := e.set(u, p, g); return err } }
	var second model.Child
	var first model.Child
	step("CHILD_DATA granted", nil, set("CHILD_DATA", true))           // PERSONALIZATION is missing: share nothing
	step("PERSONALIZATION granted", nil, set("PERSONALIZATION", true)) // no child yet
	step("a 7 month old child", []string{"6-12"}, func() (err error) {
		first, err = e.svc.AddChild(ctx, u, model.Child{Nickname: "A", BirthMonth: monthsAgo(7)})
		return
	})
	step("a 40 month old child", []string{"6-12", "36-72"}, func() (err error) {
		second, err = e.svc.AddChild(ctx, u, model.Child{Nickname: "B", BirthMonth: monthsAgo(40)})
		return
	})
	step("the first is edited to 3 months", []string{"0-6", "36-72"}, func() error {
		first.BirthMonth = monthsAgo(3)
		_, err := e.svc.UpdateChild(ctx, u, first)
		return err
	})
	step("the second is removed", []string{"0-6"}, func() error { return e.svc.RemoveChild(ctx, u, second.ID) })

	before := len(profileEvents(e, u))
	if _, err := e.set(u, "PERSONALIZATION", true); err != nil || len(profileEvents(e, u)) != before { // same answer: no row, no event
		t.Fatalf("repeated grant: %v, %d events", err, len(profileEvents(e, u)))
	}
	if _, err := e.set(u, "MARKETING", true); err != nil || len(profileEvents(e, u)) != before { // not a purpose of the profile
		t.Fatalf("marketing: %v, %d events", err, len(profileEvents(e, u)))
	}
	step("PERSONALIZATION withdrawn", []string{}, set("PERSONALIZATION", false))
	step("PERSONALIZATION granted again", []string{"0-6"}, set("PERSONALIZATION", true))
	step("CHILD_DATA withdrawn (children are deleted)", []string{}, set("CHILD_DATA", false))
}

// The daily job repeats the profile of the users whose child moved into a new band in the last week, and of nobody else.
func TestRepublishBands(t *testing.T) {
	e := newConsentEnv(t)
	mk := func(months int) string {
		u := e.bare("ACTIVE")
		for _, p := range []string{"PERSONALIZATION", "CHILD_DATA"} {
			if _, err := e.set(u, p, true); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.svc.AddChild(ctx, u, model.Child{Nickname: "X", BirthMonth: monthsAgo(months)}); err != nil {
			t.Fatal(err)
		}
		return u
	}
	crossed, steady, ancient := mk(6), mk(7), mk(72)
	// today is the 3rd of the month: the 6 month old child turned 6 on the 1st
	today := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month(), 3, 0, 0, 0, 0, time.UTC)
	var before = map[string]int{}
	for _, u := range []string{crossed, steady, ancient} {
		before[u] = len(profileEvents(e, u))
	}
	n, err := repository.NewProfile(e.pool).RepublishBands(ctx, today)
	if err != nil || n != 2 {
		t.Fatalf("%d users, %v (want the 6 and the 72 month old: the second one left its last band)", n, err)
	}
	for u, want := range map[string]int{crossed: 1, steady: 0, ancient: 1} {
		if got := len(profileEvents(e, u)) - before[u]; got != want {
			t.Errorf("%s: %d new events, want %d", fmt.Sprint(map[string]string{crossed: "crossed", steady: "steady", ancient: "ancient"}[u]), got, want)
		}
	}
	if ev := profileEvents(e, ancient); len(ev[len(ev)-1]) != 0 {
		t.Errorf("a child of 72 months is in no band: %v", ev[len(ev)-1])
	}
}
