package postgres_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/health"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
)

// startPostgres runs a throwaway Postgres 17 (docs/backend-steps.html principle 6: no
// mocked databases) and returns it with a superuser DSN.
func startPostgres(t *testing.T) (*tcpostgres.PostgresContainer, string) {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:17",
		tcpostgres.WithDatabase("catalog"),
		tcpostgres.WithUsername("owner"),
		tcpostgres.WithPassword("owner-pw"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	return c, dsn
}

// secretFile writes content to a file and returns it as a config.SecretFile, the way a
// service receives a Vault Agent rendered credential.
func secretFile(t *testing.T, content string) (config.SecretFile, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "database_url")
	if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var f config.SecretFile
	if err := f.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	return f, path
}

func TestOpenConnectsWithTheCredentialFile(t *testing.T) {
	_, dsn := startPostgres(t)
	url, _ := secretFile(t, dsn)
	ctx := context.Background()

	pool, err := postgres.Open(ctx, url, postgres.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	var u string
	if err := pool.QueryRow(ctx, "SELECT current_user").Scan(&u); err != nil || u != "owner" {
		t.Errorf("current_user = %q, %v; want owner", u, err)
	}
}

// Vault rotates credentials by rewriting the file with a different user. Connections opened
// after that must use the new user, without restarting the service.
func TestNewConnectionsUseTheRotatedCredential(t *testing.T) {
	_, dsn := startPostgres(t)
	url, path := secretFile(t, dsn)
	ctx := context.Background()
	pool, err := postgres.Open(ctx, url, postgres.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "CREATE ROLE rotated LOGIN PASSWORD 'rotated-pw'"); err != nil {
		t.Fatal(err)
	}

	rotated := strings.Replace(dsn, "owner:owner-pw@", "rotated:rotated-pw@", 1)
	if err := os.WriteFile(path, []byte(rotated+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pool.Reset() // drop existing connections, as MaxConnLifetime eventually does

	var u string
	if err := pool.QueryRow(ctx, "SELECT current_user").Scan(&u); err != nil || u != "rotated" {
		t.Errorf("after rotation current_user = %q, %v; want rotated", u, err)
	}
}

func TestRuntimeParamsApplyToEveryConnection(t *testing.T) {
	_, dsn := startPostgres(t)
	url, _ := secretFile(t, dsn)
	ctx := context.Background()
	show := func(opts postgres.Options) string {
		pool, err := postgres.Open(ctx, url, opts)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		var v string
		if err := pool.QueryRow(ctx, "SHOW plan_cache_mode").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	if got := show(postgres.Options{RuntimeParams: map[string]string{"plan_cache_mode": "force_custom_plan"}}); got != "force_custom_plan" {
		t.Errorf("with the option plan_cache_mode = %q", got)
	}
	if got := show(postgres.Options{}); got != "auto" {
		t.Errorf("without it plan_cache_mode = %q, want the server's auto (other services are unaffected)", got)
	}
}

func TestOpenFailsFastWithoutLeakingThePassword(t *testing.T) {
	url, _ := secretFile(t, "postgres://app:s3cr3t-pw@127.0.0.1:1/catalog?sslmode=disable&connect_timeout=2")

	start := time.Now()
	_, err := postgres.Open(context.Background(), url, postgres.Options{})

	if err == nil {
		t.Fatal("expected an error for an unreachable database")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("Open took %s to fail", took)
	}
	if strings.Contains(err.Error(), "s3cr3t-pw") {
		t.Errorf("password leaked into the error: %v", err)
	}
}

func TestOpenRejectsAMalformedURLWithoutLeakingIt(t *testing.T) {
	url, _ := secretFile(t, "postgres://app:s3cr3t-pw@host:notaport/catalog")

	_, err := postgres.Open(context.Background(), url, postgres.Options{})

	if err == nil || strings.Contains(err.Error(), "s3cr3t-pw") {
		t.Errorf("err = %v, want a parse error without the password", err)
	}
}

// B1.4's acceptance check: Postgres down → /readyz 503, /livez still 200.
func TestReadinessFollowsPostgres(t *testing.T) {
	container, dsn := startPostgres(t)
	url, _ := secretFile(t, dsn)
	ctx := context.Background()
	pool, err := postgres.Open(ctx, url, postgres.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	logger, err := logging.New(io.Discard, logging.Config{Service: "catalog", Env: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	h := health.New(logger, 2*time.Second, postgres.Check(pool))

	if code, body := probe(t, h.Readyz); code != http.StatusOK {
		t.Fatalf("readyz with postgres up = %d %v", code, body)
	}

	stop := 5 * time.Second
	if err := container.Stop(ctx, &stop); err != nil {
		t.Fatal(err)
	}

	if code, body := probe(t, h.Readyz); code != http.StatusServiceUnavailable || !strings.Contains(body, `"postgres":"fail"`) {
		t.Errorf("readyz with postgres down = %d %s, want 503 naming postgres", code, body)
	}
	if code, _ := probe(t, h.Livez); code != http.StatusOK {
		t.Errorf("livez with postgres down = %d, want 200", code)
	}
}

func probe(t *testing.T, h http.HandlerFunc) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("probe body is not JSON: %q", rec.Body.String())
	}
	return rec.Code, rec.Body.String()
}
