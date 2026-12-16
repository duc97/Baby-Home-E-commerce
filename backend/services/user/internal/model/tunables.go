package model

import (
	"errors"
	"fmt"
	"time"
)

// Tunables is what an operator may change at runtime through the config service (scope svc-user): the abuse limits of the OTP
// and the step-up, and only to make them STRICTER. Every value is read when it is checked, none is stored with a code or a
// session: a code issued before a change is judged by the new attempt limit (its attempt count is in the cache), but keeps the
// lifetime and the HMAC it was issued with. Plain numbers (the unit is in the name).
type Tunables struct {
	MaxAttempts          int `json:"maxAttempts"`          // wrong codes on one request before it is dead
	CooldownSeconds      int `json:"cooldownSeconds"`      // between two codes to one phone
	PhoneSendsPerHour    int `json:"phoneSendsPerHour"`    // sign-in codes to one phone
	PasswordTriesPerHour int `json:"passwordTriesPerHour"` // password checks on one phone: anyone can spend them, so a victim's login waits
	IPRequestsPerHour    int `json:"ipRequestsPerHour"`    // OTP requests from one IP (an office shares one)
	StepUpStrikes        int `json:"stepUpStrikes"`        // wrong step-up signatures in a row that end the staff session; not atomic, a race may let one more through
}

// DefaultTunables are today's values (the constants of this package, the loosest allowed).
func DefaultTunables() Tunables {
	return Tunables{MaxAttempts, int(Cooldown / time.Second), PhoneSendsPerHr, PasswordTriesPerHr, IPRequestsPerHr, StepUpStrikes}
}

// Cooldown is the wait between two codes to one phone.
func (t Tunables) Cooldown() time.Duration { return time.Duration(t.CooldownSeconds) * time.Second }

// Validate is the bounds. A value may only be stricter than the default (fewer tries, a longer wait) and not so strict that the
// limit locks the shopper out of their own account: whoever knows a phone can spend its hourly counters, so each floor is what an attacker still needs several requests to exhaust. The deletion and reset codes' cap (2 an hour) is not here: it has no room to tighten. Loosening
// needs a code change and a deploy, on purpose: an ADMIN can make the service stricter at runtime and never weaker.
func (t Tunables) Validate() error {
	d := DefaultTunables()
	in := func(name string, v, lo, hi int) error {
		if v < lo || v > hi {
			return fmt.Errorf("%s must be %d to %d (the default is the loosest allowed)", name, lo, hi)
		}
		return nil
	}
	return errors.Join(
		in("maxAttempts", t.MaxAttempts, 3, d.MaxAttempts),
		in("cooldownSeconds", t.CooldownSeconds, d.CooldownSeconds, 120), // well under the code's 300 s life
		in("phoneSendsPerHour", t.PhoneSendsPerHour, 4, d.PhoneSendsPerHour),
		in("passwordTriesPerHour", t.PasswordTriesPerHour, 5, d.PasswordTriesPerHour),
		in("ipRequestsPerHour", t.IPRequestsPerHour, 6, d.IPRequestsPerHour),
		in("stepUpStrikes", t.StepUpStrikes, 3, d.StepUpStrikes),
	)
}
