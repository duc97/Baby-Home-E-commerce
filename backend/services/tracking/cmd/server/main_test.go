package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

// A short HMAC key makes the user codes guessable, so the service refuses it before it opens a connection or a port.
func TestAShortPseudonymKeyIsRefusedAtStart(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "k")
	if err := os.WriteFile(keyFile, []byte("too-short"), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"ENV": "dev", "NATS_URL": "nats://127.0.0.1:1", "KAFKA_BROKERS": "127.0.0.1:1", "PSEUDONYM_KEY_FILE": keyFile} {
		t.Setenv("TRACKING_"+k, v)
	}
	cfg, err := config.Load[Config](serviceName)
	if err != nil {
		t.Fatal(err)
	}
	err = serve(context.Background(), slog.New(slog.DiscardHandler), new(slog.LevelVar), cfg)
	if err == nil || !strings.Contains(err.Error(), "at least 32") {
		t.Errorf("serve with a 9 byte key: %v", err)
	}
}
