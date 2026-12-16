package ratelimit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
)

// Tunables is what an operator may change at runtime through the config service (scope svc-gateway, key "rateLimits"): the
// per-field limits and the two fallbacks. The set of fields is the code's: a payload changes a field's values, never adds or
// removes one. The fixed security limits (staff, admin sign-in, export, CSP) are not here.
type Tunables struct {
	Fields   map[string]Limit `json:"fields"`
	Unlisted Limit            `json:"unlisted"`
	Unknown  Limit            `json:"unknown"`
}

// Defaults are today's limits.
func Defaults() Tunables {
	return Tunables{Fields: maps.Clone(limits), Unlisted: unlisted, Unknown: unknown}
}

const (
	minEvery   = time.Millisecond // the floor: a config cannot switch a limit off
	maxEvery   = time.Minute      // the ceiling: nor lock every client out
	minBurst   = 3
	maxBurst   = 10_000
	tightEvery = time.Second // a limit this slow by default guards a write, an SMS or stock: a config may only tighten it
)

// Validate is the bounds: every limit between one request a millisecond and one a minute, a burst of 3 to 10000, and every field
// of the code present (a payload with "fields": null must not remove them). A limit that is one a second or slower by default
// (every write, the SMS and account deletion, the unknown-document fallback) may only be tightened: Every no lower and Burst
// no higher than the code's.
func (t Tunables) Validate() error {
	bad := func(name string, l, def Limit) error {
		if l.Every < minEvery || l.Every > maxEvery || l.Burst < minBurst || l.Burst > maxBurst {
			return fmt.Errorf("%s: every must be %s to %s and burst %d to %d", name, minEvery, maxEvery, minBurst, maxBurst)
		}
		if def.Every >= tightEvery && (l.Every < def.Every || l.Burst > def.Burst) {
			return fmt.Errorf("%s: may only be tightened: every at least %s and burst at most %d", name, def.Every, def.Burst)
		}
		return nil
	}
	errs := []error{bad("unlisted", t.Unlisted, unlisted), bad("unknown", t.Unknown, unknown)}
	for f, l := range t.Fields {
		if def, known := limits[f]; !known {
			errs = append(errs, fmt.Errorf("fields.%s: the gateway has no such field", f))
		} else {
			errs = append(errs, bad("fields."+f, l, def))
		}
	}
	for f := range limits {
		if _, ok := t.Fields[f]; !ok {
			errs = append(errs, fmt.Errorf("fields.%s is missing", f))
		}
	}
	return errors.Join(errs...)
}

type limitJSON struct {
	Every dynconfig.Duration `json:"every"`
	Burst int                `json:"burst"`
}

// MarshalJSON writes {"every": "200ms", "burst": 30}.
func (l Limit) MarshalJSON() ([]byte, error) {
	return json.Marshal(limitJSON{dynconfig.Duration(l.Every), l.Burst})
}

// UnmarshalJSON starts from the value already there, so a struct field may name one key; a map entry starts empty and so must
// name both, or Validate refuses it. An unknown key is an error, as in the rest of the payload.
func (l *Limit) UnmarshalJSON(b []byte) error {
	w := limitJSON{dynconfig.Duration(l.Every), l.Burst}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&w); err != nil {
		return err
	}
	l.Every, l.Burst = time.Duration(w.Every), w.Burst
	return nil
}

// WithTunables makes the limiter read its limits from get at every request (the config service's), instead of Defaults.
func (l *Limiter) WithTunables(get func() Tunables) *Limiter {
	l.tun = get
	return l
}

func (l *Limiter) tunables() Tunables {
	if l.tun != nil {
		return l.tun()
	}
	return Defaults()
}
