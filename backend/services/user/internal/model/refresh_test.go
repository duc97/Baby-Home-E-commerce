package model_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

func TestRefreshExpiryIsCappedAtNinetyDaysFromTheSignIn(t *testing.T) {
	login := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	// Overwrite the 48-bit millisecond prefix so the family looks like it was created at login.
	ms := uint64(login.UnixMilli()) // #nosec G115 -- test date
	for i := 0; i < 6; i++ {
		id[i] = byte(ms >> (8 * (5 - i))) // #nosec G115 -- the low 8 bits are the point
	}
	for name, tc := range map[string]struct{ now, want time.Time }{
		"at login: the week": {login, login.Add(model.RefreshTTL)},
		"day 3: the cap":     {login.Add(3 * 24 * time.Hour), login.Add(model.RefreshFamilyCap)},
		"day 6: the cap":     {login.Add(6 * 24 * time.Hour), login.Add(model.RefreshFamilyCap)},
		"just past the cap":  {login.Add(8 * 24 * time.Hour), login.Add(model.RefreshFamilyCap)},
	} {
		if got := model.RefreshExpiry(id.String(), tc.now); !got.Equal(tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	if got := model.RefreshExpiry("nonsense", login); !got.Equal(login) {
		t.Errorf("bad id: %v, want it born expired", got)
	}
}
