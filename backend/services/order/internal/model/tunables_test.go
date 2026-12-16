package model_test

import (
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/order/internal/model"
)

// The values order ran with before they became tunable: changing one is a decision, not a refactor.
func TestDefaultTunablesAreTodaysValues(t *testing.T) {
	d := model.DefaultTunables()
	if d != (model.Tunables{ExpireAfterMinutes: 15}) || d.ExpireAfter() != 15*time.Minute || model.PaymentWindow != 10*time.Minute {
		t.Errorf("%+v", d)
	}
	if err := d.Validate(); err != nil {
		t.Error(err)
	}
}

// 13 is the payment window plus three minutes for a callback in flight; 15 is today's value and the loosest allowed.
func TestExpiryMayOnlyBeShorterAndNeverUnderThePaymentWindow(t *testing.T) {
	for min, ok := range map[int]bool{0: false, 10: false, 12: false, 13: true, 14: true, 15: true, 16: false, 20: false} {
		if err := (model.Tunables{ExpireAfterMinutes: min}).Validate(); (err == nil) != ok {
			t.Errorf("%d minutes: %v", min, err)
		}
	}
}
