package main

import (
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig/dynconfigtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

// What an operator writes to scope svc-user meets the real payload type and its bounds.
func TestThePayloadOfScopeSvcUser(t *testing.T) {
	def := model.DefaultTunables()
	src, err := dynconfig.New(dynconfig.Options[model.Tunables]{Service: serviceName, Defaults: def, Validate: model.Tunables.Validate})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := src.Parse([]byte(`{}`)); err != nil || got != def {
		t.Fatalf("{} must be the defaults: %v %+v", err, got)
	}
	want := def
	want.MaxAttempts = 3
	if got, err := src.Parse([]byte(`{"maxAttempts":3}`)); err != nil || got != want {
		t.Fatalf("a tighter value changes its own key only: %v %+v", err, got)
	}
	for name, payload := range map[string]string{
		"an unknown key": `{"maxAttempt":3}`, "looser": `{"maxAttempts":9}`, "a shorter cooldown": `{"cooldownSeconds":30}`,
		"below the floor": `{"ipRequestsPerHour":3}`,
	} {
		if _, err := src.Parse([]byte(payload)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A running user follows its scope over the real client.
func TestUserFollowsItsScope(t *testing.T) {
	sc := dynconfigtest.New(t)
	src := dynconfigtest.Source(t, sc, model.DefaultTunables(), model.Tunables.Validate)
	sc.Put(`{"cooldownSeconds":120}`)
	dynconfigtest.Eventually(t, "applied", func() bool { return src.Get().CooldownSeconds == 120 })
	if got := src.Get(); got.MaxAttempts != model.MaxAttempts {
		t.Fatalf("a key left out keeps its default: %+v", got)
	}
}
