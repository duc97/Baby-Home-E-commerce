package main

import (
	"context"
	"log/slog"
	"testing"
)

// Until a real provider exists, only a developer's machine may run the log sender: a deployment that did would swallow every message.
func TestOnlyDevMayRunTheLogSender(t *testing.T) {
	for _, cfg := range []Config{{Env: "prod"}, {Env: "staging"}, {Env: ""}} {
		if err := serve(context.Background(), slog.New(slog.DiscardHandler), new(slog.LevelVar), cfg); err == nil {
			t.Errorf("ENV %q was allowed to start", cfg.Env)
		}
	}
}
