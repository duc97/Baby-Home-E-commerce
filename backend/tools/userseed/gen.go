package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

const (
	minUsers = 10
	maxUsers = 100_000
	// policyVersion is the privacy policy every consent in the data refers to.
	policyVersion = "2026-09-01"
)

// refNow is "today" for the generated data: a fixed instant, so the same seed always gives the
// same rows however late it is run.
var refNow = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

var namespace = uuid.NewSHA1(uuid.NameSpaceURL, []byte("https://github.com/duc97/Baby-Home-E-commerce/seed/user"))

// seedID is the fixed UUID of one seeded row, e.g. seedID("user", "u00001").
func seedID(kind, key string) string {
	return uuid.NewSHA1(namespace, []byte(kind+":"+key)).String()
}

type division struct{ Code, Name, Level, Parent string } // Parent "" for a province

type user struct {
	ID, Phone, Email, FullName, Province, Stage, Status string
	DOB                                                 time.Time
	CreatedAt                                           time.Time
	DeletedAt                                           *time.Time
}

type role struct{ UserID, Role, GrantedBy string }

type child struct {
	ID, UserID, Nickname, Gender string
	BirthMonth                   time.Time
}

type address struct {
	ID, UserID, Label, Recipient, Phone, Province, Ward, Street string
	Default                                                     bool
	CreatedAt                                                   time.Time
}

type consent struct {
	ID, UserID, Purpose, Policy, Source string
	Granted                             bool
	At                                  time.Time
}

type pref struct {
	UserID, Topic string
	Enabled       bool
}

type dataset struct {
	Divisions []division
	Users     []user
	Roles     []role
	Children  []child
	Addresses []address
	Consents  []consent
	Prefs     []pref
}

// generate builds n synthetic users and everything that hangs off them. It is pure: no clock,
// no global state, so a seed and a count fully determine the result.
//
// Contact details cannot belong to a real person: emails are on example.test (reserved by
// RFC 2606), and phone numbers are +84 followed by 1 and eight digits — a national number
// starting with 1 is, as far as we know, not allocated to any subscriber (assumption: the old
// 01x mobile numbers were moved to 03x/05x/07x/08x in 2018).
func generate(seed uint64, n int) (dataset, error) {
	if n < minUsers || n > maxUsers {
		return dataset{}, fmt.Errorf("count %d out of range (%d..%d)", n, minUsers, maxUsers)
	}
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) // #nosec G404 -- reproducible synthetic data, not a secret
	ds := dataset{Divisions: divisions()}
	provinces := make([]division, 0, len(provinceNames))
	wardsOf := map[string][]division{}
	for _, d := range ds.Divisions {
		if d.Level == "PROVINCE" {
			provinces = append(provinces, d)
		} else {
			wardsOf[d.Parent] = append(wardsOf[d.Parent], d)
		}
	}

	phones := map[string]bool{}
	newPhone := func() string {
		for {
			p := fmt.Sprintf("+841%08d", r.IntN(100_000_000))
			if !phones[p] {
				phones[p] = true
				return p
			}
		}
	}

	for i := 0; i < n; i++ {
		key := fmt.Sprintf("u%05d", i+1)
		id := seedID("user", key)
		created := refNow.Add(-time.Duration(r.IntN(730*24)) * time.Hour)
		status := "ACTIVE"
		switch f := r.Float64(); {
		case i < 3: // the staff stay active
		case f < 0.01:
			status = "DELETED"
		case f < 0.03:
			status = "LOCKED"
		}

		if status == "DELETED" {
			deleted := created.Add(time.Duration(r.IntN(int(refNow.Sub(created)/time.Hour))+1) * time.Hour)
			ds.Users = append(ds.Users, user{ID: id, Status: status, CreatedAt: created, DeletedAt: &deleted})
			continue
		}

		female := r.Float64() < 0.85
		name := fullName(r, female)
		phone := newPhone()
		u := user{
			ID: id, Phone: phone, FullName: name, Status: status, CreatedAt: created,
			DOB:      time.Date(1980+r.IntN(25), time.Month(1+r.IntN(12)), 1+r.IntN(28), 0, 0, 0, 0, time.UTC),
			Province: pick(r, provinces).Code,
		}
		if r.Float64() < 0.6 {
			u.Email = fmt.Sprintf("%s.%d@example.test", asciiSlug(name), i+1)
		}

		kids := children(r, id, key)
		u.Stage = stage(r, kids)
		ds.Users = append(ds.Users, u)
		ds.Children = append(ds.Children, kids...)

		for k, a := range addresses(r, id, key, name, phone, provinces, wardsOf, created) {
			a.Default = k == 0
			ds.Addresses = append(ds.Addresses, a)
		}
		ds.Consents = append(ds.Consents, consents(r, id, key, created, len(kids) > 0)...)
		for _, t := range []struct {
			topic string
			p     float64
		}{{"ORDER", 0.95}, {"TIP", 0.6}, {"PROMO", 0.4}} {
			ds.Prefs = append(ds.Prefs, pref{UserID: id, Topic: t.topic, Enabled: r.Float64() < t.p})
		}
	}

	admin := ds.Users[0].ID
	ds.Roles = []role{
		{UserID: admin, Role: "ADMIN", GrantedBy: admin},
		{UserID: ds.Users[1].ID, Role: "CONTENT_EDITOR", GrantedBy: admin},
		{UserID: ds.Users[2].ID, Role: "SUPPORT", GrantedBy: admin},
	}
	return ds, nil
}

func divisions() []division {
	var out []division
	for i, name := range provinceNames {
		out = append(out, division{Code: fmt.Sprintf("SYN-%02d", i+1), Name: name, Level: "PROVINCE"})
	}
	for i := range provinceNames {
		for w := 1; w <= wardsPerProvince; w++ {
			out = append(out, division{
				Code: fmt.Sprintf("SYN-%02d-%03d", i+1, w), Name: fmt.Sprintf("Phường %d", w),
				Level: "WARD", Parent: fmt.Sprintf("SYN-%02d", i+1),
			})
		}
	}
	return out
}

func pick[T any](r *rand.Rand, xs []T) T { return xs[r.IntN(len(xs))] }

// notAfterNow caps t at refNow: nothing in the data may be dated after "today".
func notAfterNow(t time.Time) time.Time {
	if t.After(refNow) {
		return refNow
	}
	return t
}

func fullName(r *rand.Rand, female bool) string {
	middle, given := maleMiddle, maleGiven
	if female {
		middle, given = femaleMiddle, femaleGiven
	}
	return pick(r, surnames) + " " + pick(r, middle) + " " + pick(r, given)
}

// asciiSlug lowercases and strips diacritics and everything but letters and digits.
func asciiSlug(s string) string {
	s = strings.NewReplacer("đ", "d", "Đ", "d").Replace(s)
	var b strings.Builder
	for _, c := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, c):
		case unicode.IsLetter(c) || unicode.IsDigit(c):
			b.WriteRune(unicode.ToLower(c))
		}
	}
	return b.String()
}

func children(r *rand.Rand, userID, key string) []child {
	count := 0
	switch f := r.Float64(); {
	case f < 0.25:
	case f < 0.65:
		count = 1
	case f < 0.93:
		count = 2
	default:
		count = 3
	}
	out := make([]child, count)
	for k := range out {
		months := r.IntN(80) // up to ~6.5 years old
		born := time.Date(refNow.Year(), refNow.Month()-time.Month(months), 1, 0, 0, 0, 0, time.UTC)
		c := child{ID: seedID("child", fmt.Sprintf("%s-%d", key, k+1)), UserID: userID, Nickname: pick(r, nicknames), BirthMonth: born}
		if f := r.Float64(); f < 0.4 {
			c.Gender = "FEMALE"
		} else if f < 0.8 {
			c.Gender = "MALE"
		}
		out[k] = c
	}
	return out
}

// stage follows the youngest child; without children a user is expecting or something else.
func stage(r *rand.Rand, kids []child) string {
	if len(kids) == 0 {
		if r.Float64() < 0.25 {
			return "PREGNANT"
		}
		return "OTHER"
	}
	youngest := 1 << 30
	for _, c := range kids {
		age := (refNow.Year()-c.BirthMonth.Year())*12 + int(refNow.Month()-c.BirthMonth.Month())
		youngest = min(youngest, age)
	}
	switch {
	case youngest < 12:
		return "NEWBORN"
	case youngest < 36:
		return "TODDLER"
	}
	return "PRESCHOOL"
}

func addresses(r *rand.Rand, userID, key, name, phone string, provinces []division, wardsOf map[string][]division, created time.Time) []address {
	count := 1
	switch f := r.Float64(); {
	case f >= 0.9:
		count = 3
	case f >= 0.6:
		count = 2
	}
	out := make([]address, count)
	for k := range out {
		p := pick(r, provinces)
		recipient, ph := name, phone
		if k > 0 && r.Float64() < 0.5 { // a gift or a relative's home
			recipient, ph = fullName(r, r.Float64() < 0.5), fmt.Sprintf("+841%08d", r.IntN(100_000_000))
		}
		out[k] = address{
			ID: seedID("address", fmt.Sprintf("%s-%d", key, k+1)), UserID: userID,
			Label: pick(r, addressLabels), Recipient: recipient, Phone: ph,
			Province: p.Code, Ward: pick(r, wardsOf[p.Code]).Code,
			Street:    fmt.Sprintf("Số %d, ngõ %d đường %s", 1+r.IntN(200), 1+r.IntN(60), pick(r, streets)),
			CreatedAt: notAfterNow(created.Add(time.Duration(k) * 24 * time.Hour)),
		}
	}
	return out
}

// consents records what each user agreed to at sign-up, plus a later withdrawal for some:
// the current state is the newest row per purpose (database-design.html §3).
func consents(r *rand.Rand, userID, key string, created time.Time, hasChildren bool) []consent {
	source := pick(r, []string{"WEB", "IOS", "ANDROID"})
	var out []consent
	add := func(purpose string, granted bool, at time.Time) {
		out = append(out, consent{
			ID: seedID("consent", fmt.Sprintf("%s-%s-%d", key, purpose, len(out))), UserID: userID,
			Purpose: purpose, Granted: granted, Policy: policyVersion, Source: source, At: at,
		})
	}
	add("TERMS", true, created)
	add("PERSONALIZATION", r.Float64() < 0.7, created)
	marketing := r.Float64() < 0.4
	add("MARKETING", marketing, created)
	if marketing && r.Float64() < 0.25 {
		add("MARKETING", false, notAfterNow(created.Add(time.Duration(30+r.IntN(300))*24*time.Hour).Truncate(time.Second)))
	}
	add("CHILD_DATA", hasChildren, created)
	return out
}
