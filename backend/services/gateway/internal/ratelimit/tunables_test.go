package ratelimit

import (
	"encoding/json"
	"testing"
	"time"
)

// Defaults is what the gateway enforced before the limits became tunable: if one of these changes it is a decision.
func TestDefaultsAreTodaysLimits(t *testing.T) {
	d := Defaults()
	for field, want := range map[string]Limit{
		"search": {200 * time.Millisecond, 30}, "products": {50 * time.Millisecond, 100}, "viewer": {50 * time.Millisecond, 100},
		"createOrder": {time.Second, 10}, "requestAccountDeletionOtp": {20 * time.Second, 3}, "deleteAccount": {5 * time.Second, 5},
	} {
		if d.Fields[field] != want {
			t.Errorf("%s: %v, want %v", field, d.Fields[field], want)
		}
	}
	if d.Unlisted != (Limit{500 * time.Millisecond, 20}) || d.Unknown != (Limit{time.Second, 10}) {
		t.Errorf("fallbacks: %v %v", d.Unlisted, d.Unknown)
	}
	if err := d.Validate(); err != nil {
		t.Errorf("the defaults are out of bounds: %v", err)
	}
}

func TestTheLimiterReadsItsLimitsAtEveryRequest(t *testing.T) {
	b, err := json.Marshal(Defaults())
	if err != nil {
		t.Fatal(err)
	}
	var back Tunables
	if err := json.Unmarshal(b, &back); err != nil || back.Fields["search"] != limits["search"] {
		t.Fatalf("%v %+v", err, back.Fields["search"])
	}
	cur := Defaults()
	l := (&Limiter{fields: func(string) ([]string, bool) { return []string{"search"}, true }}).WithTunables(func() Tunables { return cur })
	body := `{"extensions":{"persistedQuery":{"sha256Hash":"s"}}}`
	if _, lim, _ := l.price([]byte(body)); lim != limits["search"] {
		t.Fatalf("before: %v", lim)
	}
	cur = Tunables{Fields: map[string]Limit{"search": {time.Second, 3}}, Unlisted: unlisted, Unknown: unknown} // what the config service would swap in
	if _, lim, _ := l.price([]byte(body)); lim != (Limit{time.Second, 3}) {
		t.Fatalf("after: %v", lim)
	}
}

func TestValidate(t *testing.T) {
	with := func(f func(*Tunables)) Tunables {
		t := Defaults()
		f(&t)
		return t
	}
	for name, tc := range map[string]struct {
		t  Tunables
		ok bool
	}{
		"as is":                    {with(func(*Tunables) {}), true},
		"a faster limit":           {with(func(t *Tunables) { t.Fields["search"] = Limit{time.Millisecond, 10000} }), true},
		"every under 1ms":          {with(func(t *Tunables) { t.Fields["search"] = Limit{time.Microsecond, 30} }), false},
		"every over an hour":       {with(func(t *Tunables) { t.Fields["search"] = Limit{2 * time.Hour, 30} }), false},
		"burst 0":                  {with(func(t *Tunables) { t.Fields["search"] = Limit{time.Second, 0} }), false},
		"burst over 10000":         {with(func(t *Tunables) { t.Fields["search"] = Limit{time.Second, 10001} }), false},
		"a field the code has not": {with(func(t *Tunables) { t.Fields["nope"] = Limit{time.Second, 1} }), false},
		"a field removed":          {with(func(t *Tunables) { delete(t.Fields, "search") }), false},
		"fields null":              {with(func(t *Tunables) { t.Fields = nil }), false},
		"unlisted out of bounds":   {with(func(t *Tunables) { t.Unlisted = Limit{} }), false},
		// A config must not lock everybody out of a read, nor loosen what protects money, SMS and stock.
		"a read slower than a minute":  {with(func(t *Tunables) { t.Fields["search"] = Limit{2 * time.Minute, 30} }), false},
		"a read with a burst of 2":     {with(func(t *Tunables) { t.Fields["search"] = Limit{time.Second, 2} }), false},
		"unlisted with a burst of 2":   {with(func(t *Tunables) { t.Unlisted = Limit{time.Second, 2} }), false},
		"a read looser than today":     {with(func(t *Tunables) { t.Fields["search"] = Limit{100 * time.Millisecond, 60} }), true},
		"deleteAccount tighter":        {with(func(t *Tunables) { t.Fields["deleteAccount"] = Limit{10 * time.Second, 3} }), true},
		"deleteAccount faster":         {with(func(t *Tunables) { t.Fields["deleteAccount"] = Limit{time.Second, 5} }), false},
		"deleteAccount a bigger burst": {with(func(t *Tunables) { t.Fields["deleteAccount"] = Limit{5 * time.Second, 6} }), false},
		"the OTP request faster":       {with(func(t *Tunables) { t.Fields["requestAccountDeletionOtp"] = Limit{10 * time.Second, 3} }), false},
		"createOrder faster":           {with(func(t *Tunables) { t.Fields["createOrder"] = Limit{500 * time.Millisecond, 10} }), false},
		"createOrder tighter":          {with(func(t *Tunables) { t.Fields["createOrder"] = Limit{2 * time.Second, 5} }), true},
		"unknown looser":               {with(func(t *Tunables) { t.Unknown = Limit{500 * time.Millisecond, 10} }), false},
	} {
		if err := tc.t.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	var t2 Tunables
	if err := json.Unmarshal([]byte(`{"fields":{"search":{"every":"1s"}}}`), &t2); err != nil || t2.Validate() == nil {
		t.Errorf("a map entry with one key must fail Validate: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"unknown":{"evry":"1s"}}`), &t2); err == nil {
		t.Error("a misspelt key inside a limit must be refused")
	}
}

// Get before the first apply must not hand out the package's own tables: a caller changing what it got would change every
// later answer and the limits the code enforces.
func TestDefaultsAreACopy(t *testing.T) {
	d := Defaults()
	d.Fields["search"] = Limit{time.Hour, 1}
	if Defaults().Fields["search"] != limits["search"] || limits["search"].Every != 200*time.Millisecond {
		t.Fatal("Defaults shares its map with the package")
	}
}
