package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

func TestEveryLineHasComponentAndVersion(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})

	logger.Info("plain")
	logging.Component(logger, "db").Info("pool opened")

	all := lines(t, buf)
	if all[0]["component"] != "app" {
		t.Errorf("default component = %v, want app", all[0]["component"])
	}
	if all[1]["component"] != "db" {
		t.Errorf("component = %v, want db", all[1]["component"])
	}
	for _, l := range all {
		if v, _ := l["version"].(string); v == "" {
			t.Errorf("version missing: %v", l)
		}
	}
}

func TestComponentDoesNotDuplicateTheKey(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})

	logging.Component(logging.Component(logger, "db"), "outbox").Info("x")

	if n := strings.Count(buf.String(), `"component"`); n != 1 {
		t.Errorf("component appears %d times: %s", n, buf)
	}
	if only(t, buf)["component"] != "outbox" {
		t.Errorf("innermost component should win: %s", buf)
	}
}

func TestStartupLogsConfigWithSecretsRedacted(t *testing.T) {
	type cfg struct {
		HTTPAddr string
		JWTKey   config.Secret
		DBURL    config.SecretFile
	}
	var c cfg
	c.HTTPAddr = ":8080"
	if err := c.JWTKey.UnmarshalText([]byte("hunter2")); err != nil {
		t.Fatal(err)
	}
	path := writeTempFile(t, "postgres://u:p@h/db")
	if err := c.DBURL.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})

	logging.Startup(context.Background(), logger, c)

	out := buf.String()
	if strings.Contains(out, "hunter2") || strings.Contains(out, "u:p@") {
		t.Fatalf("secret leaked: %s", out)
	}
	got := only(t, buf)
	if got["component"] != "startup" || got["go_version"] != runtime.Version() {
		t.Errorf("startup line = %v", got)
	}
	conf, _ := got["config"].(map[string]any)
	if conf["HTTPAddr"] != ":8080" || conf["DBURL"] != path || conf["JWTKey"] != "[REDACTED]" {
		t.Errorf("config = %v, want HTTPAddr, the secret file path, and a redacted key", conf)
	}
}

func TestStartupSourceIsTheCaller(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})

	logging.Startup(context.Background(), logger, struct{}{})
	_, _, line, _ := runtime.Caller(0)

	want := fmt.Sprintf("libs/go-common/logging/system_test.go:%d", line-1)
	if got := only(t, buf)["source"]; got != want {
		t.Errorf("source = %v, want the caller %q, not the helper itself", got, want)
	}
}

func TestTextFormatUsesTheSameFields(t *testing.T) {
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev", Format: logging.FormatText})

	logger.Info("ping", "phone", "0901234567")

	out := buf.String()
	if json.Valid(bytes.TrimSpace(buf.Bytes())) {
		t.Fatalf("expected text, got JSON: %s", out)
	}
	for _, want := range []string{"service=catalog", "component=app", "request_id=", "source=", "phone=[REDACTED]"} {
		if !strings.Contains(out, want) {
			t.Errorf("text line is missing %q: %s", want, out)
		}
	}
}

func TestAutoFormatIsJSONWhenNotATerminal(t *testing.T) {
	_, buf := newLogger(t, logging.Config{Service: "catalog", Env: "dev"})
	logger, _ := logging.New(buf, logging.Config{Service: "catalog", Env: "dev"})

	logger.Info("ping")

	only(t, buf) // decodes as JSON
}

func TestNewRejectsUnknownFormat(t *testing.T) {
	if _, err := logging.New(&bytes.Buffer{}, logging.Config{Service: "catalog", Env: "dev", Format: "xml"}); err == nil {
		t.Error("expected an error for format xml")
	}
}

func TestLevelCanChangeWhileRunning(t *testing.T) {
	var level slog.LevelVar
	logger, buf := newLogger(t, logging.Config{Service: "catalog", Env: "prod", Level: &level})

	logger.Debug("hidden")
	level.Set(slog.LevelDebug)
	logger.Debug("shown")

	got := only(t, buf)
	if got["msg"] != "shown" {
		t.Errorf("got %v", got)
	}
}
