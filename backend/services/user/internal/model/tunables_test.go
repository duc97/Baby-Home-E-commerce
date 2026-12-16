package model_test

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// These are the values user ran with before they became tunable: changing one is a decision, not a refactor.
func TestDefaultTunablesAreTodaysValues(t *testing.T) {
	d := model.DefaultTunables()
	if d != (model.Tunables{MaxAttempts: 5, CooldownSeconds: 60, PhoneSendsPerHour: 5, PasswordTriesPerHour: 10, IPRequestsPerHour: 10, StepUpStrikes: 5}) {
		t.Errorf("%+v", d)
	}
	if err := d.Validate(); err != nil {
		t.Error(err)
	}
}

func TestTunablesMayOnlyTighten(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*model.Tunables)
		ok     bool
	}{
		"as is":                      {func(*model.Tunables) {}, true},
		"fewer attempts":             {func(t *model.Tunables) { t.MaxAttempts = 3 }, true},
		"more attempts":              {func(t *model.Tunables) { t.MaxAttempts = 6 }, false},
		"two attempts: below floor":  {func(t *model.Tunables) { t.MaxAttempts = 2 }, false},
		"a cooldown of two minutes":  {func(t *model.Tunables) { t.CooldownSeconds = 120 }, true},
		"cooldown over two minutes":  {func(t *model.Tunables) { t.CooldownSeconds = 121 }, false},
		"shorter cooldown":           {func(t *model.Tunables) { t.CooldownSeconds = 59 }, false},
		"four sends a phone":         {func(t *model.Tunables) { t.PhoneSendsPerHour = 4 }, true},
		"three sends a phone: floor": {func(t *model.Tunables) { t.PhoneSendsPerHour = 3 }, false},
		"more sends a phone":         {func(t *model.Tunables) { t.PhoneSendsPerHour = 6 }, false},
		"five password tries":        {func(t *model.Tunables) { t.PasswordTriesPerHour = 5 }, true},
		"four password tries: floor": {func(t *model.Tunables) { t.PasswordTriesPerHour = 4 }, false},
		"more password tries":        {func(t *model.Tunables) { t.PasswordTriesPerHour = 11 }, false},
		"six requests an IP":         {func(t *model.Tunables) { t.IPRequestsPerHour = 6 }, true},
		"five requests an IP: floor": {func(t *model.Tunables) { t.IPRequestsPerHour = 5 }, false},
		"more requests an IP":        {func(t *model.Tunables) { t.IPRequestsPerHour = 11 }, false},
		"three step-up strikes":      {func(t *model.Tunables) { t.StepUpStrikes = 3 }, true},
		"two step-up strikes: floor": {func(t *model.Tunables) { t.StepUpStrikes = 2 }, false},
		"more step-up strikes":       {func(t *model.Tunables) { t.StepUpStrikes = 6 }, false},
	} {
		v := model.DefaultTunables()
		tc.change(&v)
		if err := v.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
