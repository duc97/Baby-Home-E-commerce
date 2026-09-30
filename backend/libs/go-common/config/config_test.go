package config_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

type testConfig struct {
	HTTPAddr    string            `env:"HTTP_ADDR" envDefault:":8080"`
	CacheTTL    time.Duration     `env:"CACHE_TTL" envDefault:"30s"`
	MaxConns    int               `env:"DB_MAX_CONNS,required"`
	DatabaseURL config.SecretFile `env:"DATABASE_URL_FILE,required"`
	JWTKey      config.Secret     `env:"JWT_KEY_FILE,file,required"`
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// setValid sets every required variable for service "catalog".
func setValid(t *testing.T) (dbURLPath string) {
	t.Helper()
	dbURLPath = writeFile(t, "postgres://u:p@h/catalog\n")
	t.Setenv("CATALOG_DB_MAX_CONNS", "8")
	t.Setenv("CATALOG_DATABASE_URL_FILE", dbURLPath)
	t.Setenv("CATALOG_JWT_KEY_FILE", writeFile(t, "k3y-value\n"))
	return dbURLPath
}

func requireErrContains(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error mentioning %v, got nil", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not mention %q", err, p)
		}
	}
}

func TestLoadReadsPrefixedVariables(t *testing.T) {
	dbURLPath := setValid(t)
	t.Setenv("CATALOG_CACHE_TTL", "5s")

	cfg, err := config.Load[testConfig]("catalog")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != 8 || cfg.CacheTTL != 5*time.Second || cfg.HTTPAddr != ":8080" {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if cfg.DatabaseURL.Path() != dbURLPath {
		t.Errorf("DatabaseURL path = %q, want %q", cfg.DatabaseURL.Path(), dbURLPath)
	}
	if got := cfg.JWTKey.Reveal(); got != "k3y-value" {
		t.Errorf("JWTKey = %q, want trailing newline trimmed", got)
	}
}

func TestLoadIgnoresUnprefixedVariables(t *testing.T) {
	setValid(t)
	if err := os.Unsetenv("CATALOG_DB_MAX_CONNS"); err != nil { // restored by t.Setenv's cleanup
		t.Fatal(err)
	}
	t.Setenv("DB_MAX_CONNS", "8")

	_, err := config.Load[testConfig]("catalog")
	requireErrContains(t, err, "CATALOG_DB_MAX_CONNS")
}

func TestLoadReportsEveryMissingVariableAtOnce(t *testing.T) {
	_, err := config.Load[testConfig]("catalog")
	requireErrContains(t, err, "CATALOG_DB_MAX_CONNS", "CATALOG_DATABASE_URL_FILE", "CATALOG_JWT_KEY_FILE")
}

func TestLoadNamesTheVariableWithAnInvalidValue(t *testing.T) {
	setValid(t)
	t.Setenv("CATALOG_CACHE_TTL", "soon")

	_, err := config.Load[testConfig]("catalog")
	requireErrContains(t, err, "CATALOG_CACHE_TTL")
}

func TestLoadRejectsSecretPassedAsPlainVariable(t *testing.T) {
	setValid(t)
	t.Setenv("CATALOG_DATABASE_URL", "postgres://u:p@h/catalog")

	_, err := config.Load[testConfig]("catalog")
	requireErrContains(t, err, "CATALOG_DATABASE_URL", "CATALOG_DATABASE_URL_FILE")
}

func TestLoadRejectsUnreadableSecretFile(t *testing.T) {
	setValid(t)
	t.Setenv("CATALOG_DATABASE_URL_FILE", filepath.Join(t.TempDir(), "missing"))

	_, err := config.Load[testConfig]("catalog")
	requireErrContains(t, err, "CATALOG_DATABASE_URL_FILE")
}

func TestLoadRejectsSecretTypeNotBackedByFile(t *testing.T) {
	type badConfig struct {
		Key config.Secret `env:"API_KEY"`
	}
	t.Setenv("CATALOG_API_KEY", "plain")

	_, err := config.Load[badConfig]("catalog")
	requireErrContains(t, err, "API_KEY", "_FILE")
}

func TestLoadRejectsInvalidServiceName(t *testing.T) {
	for _, name := range []string{"", "Catalog", "catalog-api", "catalog_1"} {
		if _, err := config.Load[testConfig](name); err == nil {
			t.Errorf("service name %q: expected an error", name)
		}
	}
}

func TestSecretFileReadsCurrentContentEachTime(t *testing.T) {
	path := setValid(t)
	cfg, err := config.Load[testConfig]("catalog")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("postgres://rotated@h/catalog\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := cfg.DatabaseURL.Read()
	if err != nil {
		t.Fatal(err)
	}
	if got.Reveal() != "postgres://rotated@h/catalog" {
		t.Errorf("Read() = %q, want the rotated value", got.Reveal())
	}
}

func TestSecretNeverAppearsInFormattedOutput(t *testing.T) {
	setValid(t)
	cfg, err := config.Load[testConfig]("catalog")
	if err != nil {
		t.Fatal(err)
	}
	asJSON, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	outputs := []string{
		fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg),
		fmt.Sprint(cfg.JWTKey), string(asJSON),
	}
	for _, out := range outputs {
		if strings.Contains(out, "k3y-value") {
			t.Errorf("secret leaked: %s", out)
		}
	}
}

func TestVarsListsFullNames(t *testing.T) {
	vars, err := config.Vars[testConfig]("catalog")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]config.Var{}
	for _, v := range vars {
		byName[v.Name] = v
	}
	if v := byName["CATALOG_HTTP_ADDR"]; v.Default != ":8080" || v.Required || v.Secret {
		t.Errorf("CATALOG_HTTP_ADDR = %+v", v)
	}
	if v := byName["CATALOG_DATABASE_URL_FILE"]; !v.Required || !v.Secret {
		t.Errorf("CATALOG_DATABASE_URL_FILE = %+v", v)
	}
	if len(vars) != 5 {
		t.Errorf("got %d vars, want 5: %+v", len(vars), vars)
	}
}

func TestVarsOfDifferentServicesNeverCollide(t *testing.T) {
	catalog, err := config.Vars[testConfig]("catalog")
	if err != nil {
		t.Fatal(err)
	}
	order, err := config.Vars[testConfig]("order")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, v := range catalog {
		seen[v.Name] = true
	}
	for _, v := range order {
		if seen[v.Name] {
			t.Errorf("%s is defined by both catalog and order", v.Name)
		}
	}
}

func TestExampleListsEveryVariableWithoutValues(t *testing.T) {
	out, err := config.Example[testConfig]("catalog")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"CATALOG_HTTP_ADDR=:8080\n",
		"CATALOG_DB_MAX_CONNS=\n",
		"CATALOG_DATABASE_URL_FILE=\n",
		"# secret: path to a file holding the value, required\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("example is missing %q:\n%s", want, out)
		}
	}
}
