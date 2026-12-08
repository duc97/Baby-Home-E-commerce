package postgres_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

const infra = "../../../../infra/postgres/"

// The cluster as infra/docker-compose.yml runs it: infra's own pg_hba.conf, the given init scripts and environment. It returns the
// container and a DSN builder for the network.
func cluster(t *testing.T, env map[string]string, scripts ...string) (*tcpostgres.PostgresContainer, func(user, pass, db string) string) {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	var init []string
	for _, s := range scripts {
		init = append(init, infra+"init/"+s)
	}
	c, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.WithUsername("nhabe"), tcpostgres.WithPassword("nhabe_dev_only"),
		tcpostgres.WithInitScripts(init...), testcontainers.WithEnv(env),
		testcontainers.WithFiles(
			testcontainers.ContainerFile{HostFilePath: infra + "pg_hba.conf", ContainerFilePath: "/etc/postgresql/pg_hba.conf", FileMode: 0o644},
			testcontainers.ContainerFile{HostFilePath: infra + "pg_ident.conf", ContainerFilePath: "/etc/postgresql/pg_ident.conf", FileMode: 0o644}),
		testcontainers.WithCmd("postgres", "-c", "hba_file=/etc/postgresql/pg_hba.conf", "-c", "ident_file=/etc/postgresql/pg_ident.conf"),
		tcpostgres.BasicWaitStrategies())
	if c != nil {
		t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	}
	if err != nil {
		t.Fatal(err)
	}
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "5432/tcp")
	return c, func(user, pass, db string) string {
		return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", user, pass, host, port.Port(), db)
	}
}

// The dev cluster: DEV_DB_PASSWORD gives the roles a login.
func TestClusterHardening(t *testing.T) {
	ctx := context.Background()
	_, dsn := cluster(t, map[string]string{"DEV_DB_PASSWORD": "dev_only"}, "02-service-databases.sh", "05-limits.sh")
	connect := func(user, db string) (*pgx.Conn, error) { return pgx.Connect(ctx, dsn(user, "dev_only", db)) }

	t.Run("no superuser over the network", func(t *testing.T) {
		conn, err := pgx.Connect(ctx, dsn("nhabe", "nhabe_dev_only", "postgres"))
		if err == nil {
			_ = conn.Close(ctx)
			t.Fatal("the superuser connected over TCP")
		}
		if !strings.Contains(err.Error(), "no pg_hba.conf entry") { // refused by the rule, not by a container that was not ready
			t.Errorf("superuser: %v; want no pg_hba.conf entry", err)
		}
	})
	t.Run("only the rules decide: the postgres database is open to PUBLIC", func(t *testing.T) {
		_, err := connect("cart_app", "postgres") // CONNECT on `postgres` is granted to PUBLIC, so only pg_hba.conf can refuse this
		if err == nil || !strings.Contains(err.Error(), "no pg_hba.conf entry") {
			t.Fatalf("cart_app into postgres: %v; want no pg_hba.conf entry", err)
		}
	})
	t.Run("a service role cannot enter another service's database", func(t *testing.T) {
		if conn, err := connect("cart_app", "catalog"); err == nil {
			_ = conn.Close(ctx)
			t.Fatal("cart_app connected to catalog")
		}
		conn, err := connect("cart_app", "cart")
		if err != nil {
			t.Fatalf("cart_app into cart: %v", err)
		}
		_ = conn.Close(ctx)
	})
	t.Run("limits apply to the database, whoever logs in", func(t *testing.T) {
		conn, err := connect("cart_app", "cart")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		var st, idle string
		if err := conn.QueryRow(ctx, "SELECT current_setting('statement_timeout'), current_setting('idle_in_transaction_session_timeout')").Scan(&st, &idle); err != nil {
			t.Fatal(err)
		}
		if st != "1min" || idle != "1min" {
			t.Errorf("statement_timeout = %s, idle_in_transaction_session_timeout = %s; want 1min each", st, idle)
		}
		var mst string
		m, err := connect("cart_migrator", "cart")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = m.Close(ctx) }()
		if err := m.QueryRow(ctx, "SELECT current_setting('statement_timeout')").Scan(&mst); err != nil || mst != "0" {
			t.Errorf("migrator statement_timeout = %q, %v; want 0", mst, err)
		}

		// 12 connections to cart (two are open already), the 13th is refused; catalog is unaffected.
		open := []*pgx.Conn{conn, m}
		defer func() {
			for _, o := range open[2:] {
				_ = o.Close(ctx)
			}
		}()
		for i := len(open); i < 12; i++ {
			o, err := connect("cart_app", "cart")
			if err != nil {
				t.Fatalf("connection %d: %v", i+1, err)
			}
			open = append(open, o)
		}
		if o, err := connect("cart_app", "cart"); err == nil {
			_ = o.Close(ctx)
			t.Fatal("the 13th connection to cart was accepted")
		} else if !strings.Contains(err.Error(), "too many connections") {
			t.Errorf("13th connection: %v; want too many connections", err)
		}
		other, err := connect("catalog_app", "catalog")
		if err != nil {
			t.Fatalf("catalog refused while cart is full: %v", err)
		}
		_ = other.Close(ctx)
	})
}

// Production: nothing sets DEV_DB_PASSWORD, so the static roles are only groups for Vault's short-lived `v-...` users, and vault_admin
// has no login until vault.sh setup gives it a random one.
func TestStaticRolesCannotLogIn(t *testing.T) {
	ctx := context.Background()
	c, dsn := cluster(t, nil, "02-service-databases.sh", "03-vault-admin.sh")
	for _, role := range []string{"catalog_app", "catalog_migrator", "vault_admin"} {
		if conn, err := pgx.Connect(ctx, dsn(role, "dev_only", "catalog")); err == nil {
			_ = conn.Close(ctx)
			t.Errorf("%s logged in with the dev password", role)
		}
	}
	// What Vault creates: a user with its own login, a member of the group role.
	if code, out, err := c.Exec(ctx, []string{"psql", "-U", "nhabe", "-d", "postgres", "-c", `CREATE ROLE "v-test" LOGIN PASSWORD 'x' IN ROLE catalog_app`}, tcexec.WithUser("postgres")); err != nil || code != 0 {
		b, _ := io.ReadAll(out)
		t.Fatalf("creating a member: %d, %v, %s", code, err, b)
	}
	conn, err := pgx.Connect(ctx, dsn("v-test", "x", "catalog"))
	if err != nil {
		t.Fatalf("a member of catalog_app cannot log in to catalog: %v", err)
	}
	_ = conn.Close(ctx)
}
