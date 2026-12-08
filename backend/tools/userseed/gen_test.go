package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var (
	phoneRe       = regexp.MustCompile(`^\+841[0-9]{8}$`)
	validPurposes = map[string]bool{"TERMS": true, "PERSONALIZATION": true, "MARKETING": true, "CHILD_DATA": true}
)

func TestGenerateIsDeterministic(t *testing.T) {
	a, err := generate(7, 300)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := generate(7, 300)
	if !reflect.DeepEqual(a, b) {
		t.Error("the same seed and count must give identical data")
	}
	c, _ := generate(8, 300)
	if reflect.DeepEqual(a.Users, c.Users) {
		t.Error("another seed must give other users")
	}
}

// Nothing may be dated after "today" (refNow), even a withdrawal or an address added later.
func TestNothingIsDatedInTheFuture(t *testing.T) {
	ds, err := generate(1, 3000)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range ds.Users {
		if u.CreatedAt.After(refNow) || (u.DeletedAt != nil && u.DeletedAt.After(refNow)) {
			t.Fatalf("user %s is dated after %v", u.ID, refNow)
		}
	}
	for _, a := range ds.Addresses {
		if a.CreatedAt.After(refNow) {
			t.Fatalf("address %s is dated %v, after %v", a.ID, a.CreatedAt, refNow)
		}
	}
	for _, c := range ds.Consents {
		if c.At.After(refNow) {
			t.Fatalf("consent %s is dated %v, after %v", c.ID, c.At, refNow)
		}
	}
}

func TestGenerateRejectsBadCounts(t *testing.T) {
	for _, n := range []int{-1, 0, 9, maxUsers + 1} {
		if _, err := generate(1, n); err == nil {
			t.Errorf("generate(1, %d) = nil error", n)
		}
	}
}

// Everything here is synthetic and must be recognisably so: no real mailbox, no allocated phone.
func TestGeneratedContactDetailsAreSynthetic(t *testing.T) {
	ds, err := generate(1, 1000)
	if err != nil {
		t.Fatal(err)
	}
	phones, emails := map[string]bool{}, map[string]bool{}
	for _, u := range ds.Users {
		if u.Status == "DELETED" {
			continue
		}
		if !phoneRe.MatchString(u.Phone) || phones[u.Phone] {
			t.Fatalf("user %s: phone %q is malformed or repeated", u.ID, u.Phone)
		}
		phones[u.Phone] = true
		if u.Email != "" {
			if !strings.HasSuffix(u.Email, "@example.test") || emails[u.Email] {
				t.Fatalf("user %s: email %q is not on the reserved .test domain or repeated", u.ID, u.Email)
			}
			emails[u.Email] = true
		}
	}
	for _, a := range ds.Addresses {
		if !phoneRe.MatchString(a.Phone) {
			t.Fatalf("address %s: phone %q", a.ID, a.Phone)
		}
	}
}

func TestGeneratedDataKeepsTheSchemasRules(t *testing.T) {
	ds, err := generate(1, 1500)
	if err != nil {
		t.Fatal(err)
	}
	wardProvince := map[string]string{}
	provinces := map[string]bool{}
	for _, d := range ds.Divisions {
		if d.Level == "WARD" {
			wardProvince[d.Code] = d.Parent
		} else {
			provinces[d.Code] = true
		}
	}
	byID := map[string]user{}
	for _, u := range ds.Users {
		byID[u.ID] = u
	}
	if len(byID) != 1500 {
		t.Fatalf("%d distinct users, want 1500", len(byID))
	}

	var deleted, locked int
	for _, u := range ds.Users {
		switch u.Status {
		case "DELETED":
			deleted++
			// users_deleted_scrubbed_check: nothing personal survives a deletion
			if u.DeletedAt == nil || u.Phone != "" || u.Email != "" || u.FullName != "" || !u.DOB.IsZero() || u.Province != "" || u.Stage != "" {
				t.Fatalf("deleted user %s keeps personal data: %+v", u.ID, u)
			}
		case "LOCKED":
			locked++
			fallthrough
		default:
			if u.DeletedAt != nil || u.Phone == "" || u.FullName == "" || len(u.FullName) > 100 || !provinces[u.Province] {
				t.Fatalf("active/locked user %s is inconsistent: %+v", u.ID, u)
			}
		}
	}
	if deleted == 0 || locked == 0 {
		t.Errorf("want some deleted (%d) and locked (%d) users to exercise those states", deleted, locked)
	}

	defaults := map[string]int{}
	for _, a := range ds.Addresses {
		u, ok := byID[a.UserID]
		if !ok || u.Status == "DELETED" {
			t.Fatalf("address %s belongs to a missing or deleted user", a.ID)
		}
		if wardProvince[a.Ward] != a.Province || !provinces[a.Province] {
			t.Fatalf("address %s: ward %s is not in province %s", a.ID, a.Ward, a.Province)
		}
		if len(a.Label) > 40 || len(a.Recipient) > 100 || len(a.Street) > 200 {
			t.Fatalf("address %s exceeds a length limit", a.ID)
		}
		if a.Default {
			defaults[a.UserID]++
		}
	}
	for id, n := range defaults {
		if n != 1 {
			t.Fatalf("user %s has %d default addresses", id, n)
		}
	}

	hasChild := map[string]bool{}
	for _, c := range ds.Children {
		if byID[c.UserID].Status == "DELETED" {
			t.Fatalf("child %s belongs to a deleted user", c.ID)
		}
		hasChild[c.UserID] = true
		if c.BirthMonth.Day() != 1 || c.BirthMonth.After(refNow) || len(c.Nickname) > 40 {
			t.Fatalf("child %s: birth month %v / nickname %q", c.ID, c.BirthMonth, c.Nickname)
		}
		if c.Gender != "" && c.Gender != "FEMALE" && c.Gender != "MALE" {
			t.Fatalf("child %s: gender %q", c.ID, c.Gender)
		}
	}

	latest := map[[2]string]consent{}
	for _, c := range ds.Consents {
		if !validPurposes[c.Purpose] || (c.Source != "WEB" && c.Source != "IOS" && c.Source != "ANDROID") {
			t.Fatalf("consent %s: purpose %q source %q", c.ID, c.Purpose, c.Source)
		}
		if k := [2]string{c.UserID, c.Purpose}; c.At.After(latest[k].At) {
			latest[k] = c
		}
	}
	for _, u := range ds.Users {
		if u.Status == "DELETED" {
			continue
		}
		if !latest[[2]string{u.ID, "TERMS"}].Granted {
			t.Fatalf("user %s never accepted the terms", u.ID)
		}
		// child data is only kept with consent: CHILD_DATA is granted exactly when the user has children
		if got := latest[[2]string{u.ID, "CHILD_DATA"}].Granted; got != hasChild[u.ID] {
			t.Fatalf("user %s: CHILD_DATA granted=%v but has children=%v", u.ID, got, hasChild[u.ID])
		}
	}

	var staff = map[string]string{}
	for _, r := range ds.Roles {
		staff[r.Role] = r.UserID
		if byID[r.UserID].Status != "ACTIVE" || byID[r.GrantedBy].Status != "ACTIVE" {
			t.Fatalf("role %s is held or granted by a user who is not active", r.Role)
		}
	}
	for _, role := range []string{"ADMIN", "CONTENT_EDITOR", "SUPPORT"} {
		if staff[role] == "" {
			t.Errorf("no %s", role)
		}
	}
	if len(ds.Prefs) != 3*(len(ds.Users)-deleted) {
		t.Errorf("%d notification preferences, want 3 per non-deleted user", len(ds.Prefs))
	}
	if got := ds.Users[0].CreatedAt; got.After(refNow) || got.Before(refNow.Add(-3*365*24*time.Hour)) {
		t.Errorf("created_at %v is outside the last three years", got)
	}
}
