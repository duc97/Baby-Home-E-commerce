package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/cache/cachetest"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	eventsv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/testdb"
)

func TestRolesCommand(t *testing.T) {
	dbURL := testdb.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh")
	ctx := context.Background()
	pool, err := postgres.Open(ctx, dbURL, postgres.Options{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, phone_e164) VALUES ('00000000-0000-7000-8000-000000000001', '+84901000001')`); err != nil {
		t.Fatal(err)
	}
	cfg := cliConfig{Env: "dev", DatabaseURL: dbURL}
	admins := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_roles WHERE role = 'ADMIN'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	for _, tc := range []struct {
		name, stdin, revoke string
		both                bool // -bootstrap-admin and -revoke-role together
		code, admins        int
	}{
		{"a role that does not exist is usage, before connecting", "0901000001\n", "OWNER", false, 2, 0},
		{"both flags together are usage", "0901000001\n", "ADMIN", true, 2, 0},
		{"a number that is no mobile phone is usage", "12345\n", "", false, 2, 0},
		{"no phone on stdin is usage", "", "", false, 2, 0},
		{"an unknown account is refused", "0901000009\n", "", false, 1, 0},
		{"the first admin", "0901000001\n", "", false, 0, 1},
		{"a second bootstrap is refused", "090 100 0001\n", "", false, 1, 1},
		{"revoking a role not held is refused", "0901000001\n", "SUPPORT", false, 1, 1},
		{"revoking the admin", "+84901000001", "ADMIN", false, 0, 0}, // no trailing newline: the phone is the whole input
	} {
		if got := roles(ctx, cfg, strings.NewReader(tc.stdin), tc.revoke == "" || tc.both, false, tc.revoke, false); got != tc.code || admins() != tc.admins {
			t.Errorf("%s: exit %d with %d admins, want %d and %d", tc.name, got, admins(), tc.code, tc.admins)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM admin_audit_log WHERE request_id LIKE 'cli-%' AND action IN ('role.grant', 'role.revoke')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("audit rows with a cli request id = %d, %v; want grant and revoke", n, err)
	}
	for i, want := range []struct{ code, admins int }{{0, 1}, {1, 1}} { // -grant-admin needs no "no admin yet"; a held role is refused
		if got := roles(ctx, cfg, strings.NewReader("0901000001\n"), false, true, "", false); got != want.code || admins() != want.admins {
			t.Errorf("-grant-admin #%d: exit %d with %d admins, want %d and %d", i+1, got, admins(), want.code, want.admins)
		}
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	f()
	_ = w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

func TestEnrollPasskeyCommand(t *testing.T) {
	dbURL := testdb.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh")
	cacheURL := cachetest.Start(t, cachetest.Servers["redis"])
	ctx := context.Background()
	pool, err := postgres.Open(ctx, dbURL, postgres.Options{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, phone_e164) VALUES ('00000000-0000-7000-8000-000000000001', '+84901000001'), ('00000000-0000-7000-8000-000000000002', '+84901000002')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_roles (user_id, role, granted_by) VALUES ('00000000-0000-7000-8000-000000000001', 'ADMIN', '00000000-0000-7000-8000-000000000001')`); err != nil {
		t.Fatal(err)
	}
	c, err := cache.Open(cacheURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	audits := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM admin_audit_log WHERE action = 'passkey.enroll_code' AND request_id LIKE 'cli-%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	withCache, withoutCache := cliConfig{Env: "dev", DatabaseURL: dbURL, CacheURL: cacheURL}, cliConfig{Env: "dev", DatabaseURL: dbURL}
	// the code goes to stdout alone, and its hash is what the cache holds, for the account, with a TTL
	out := captureStdout(t, func() { roles(ctx, withCache, strings.NewReader("0901000001\n"), false, false, "", true) })
	code, logs, _ := strings.Cut(out, "\n") // the code is the first line, the log lines follow and never repeat it
	if !regexp.MustCompile(`^[A-Z2-7]{26}$`).MatchString(code) || strings.Contains(logs, code) {
		t.Fatalf("stdout = %q, want the 26-character code first and not again", out)
	}
	raw, _ := cacheURL.Read()
	opts, _ := redis.ParseURL(raw.Reveal())
	rdb := redis.NewClient(opts)
	t.Cleanup(func() { _ = rdb.Close() })
	h := sha256.Sum256([]byte(code))
	key := "admin:enroll:" + hex.EncodeToString(h[:])
	if uid, err := rdb.Get(ctx, key).Result(); err != nil || uid != "00000000-0000-7000-8000-000000000001" {
		t.Errorf("cache %s = %q, %v", key, uid, err)
	}
	if ttl, _ := rdb.TTL(ctx, key).Result(); ttl <= 14*time.Minute || ttl > 15*time.Minute {
		t.Errorf("code TTL = %v, want about 15 minutes", ttl)
	}

	for _, tc := range []struct {
		name, stdin string
		cfg         cliConfig
		bootstrap   bool
		code        int
		audits      int
	}{
		{"it needs the cache URL, before connecting", "0901000001\n", withoutCache, false, 2, 1},
		{"it excludes the other commands", "0901000001\n", withCache, true, 2, 1},
		{"an account without a role is refused", "0901000002\n", withCache, false, 1, 1},
		{"an unknown account is refused", "0901000009\n", withCache, false, 1, 1},
		{"a staff account gets another code", "0901000001\n", withCache, false, 0, 2},
	} {
		if got := roles(ctx, tc.cfg, strings.NewReader(tc.stdin), tc.bootstrap, false, "", true); got != tc.code || audits() != tc.audits {
			t.Errorf("%s: exit %d with %d audit rows, want %d and %d", tc.name, got, audits(), tc.code, tc.audits)
		}
	}
}

// -republish-consents gives tracking the consents that were answered before it existed (B8.6): one consent.changed event per
// purpose of every ACTIVE account, with the answer in force and the time it was given. Not the sign-up terms, not a deleted account.
func TestRepublishConsentsCommand(t *testing.T) {
	dbURL := testdb.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh")
	ctx := context.Background()
	pool, err := postgres.Open(ctx, dbURL, postgres.Options{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	const a, b, gone = "00000000-0000-7000-8000-00000000000a", "00000000-0000-7000-8000-00000000000b", "00000000-0000-7000-8000-00000000000c"
	for _, q := range []string{
		`INSERT INTO users (id, phone_e164) VALUES ('` + a + `', '+84901000010'), ('` + b + `', '+84901000011')`,
		`INSERT INTO users (id, status, deleted_at) VALUES ('` + gone + `', 'DELETED', now())`,
		`INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source, created_at) VALUES
		 ('00000000-0000-7000-8000-000000000101', '` + a + `', 'PERSONALIZATION', true,  '2026-09-01', 'WEB', '2026-10-01 10:00:00+00'),
		 ('00000000-0000-7000-8000-000000000102', '` + a + `', 'PERSONALIZATION', false, '2026-09-01', 'WEB', '2026-11-01 10:00:00+00'),
		 ('00000000-0000-7000-8000-000000000103', '` + a + `', 'CHILD_DATA',      true,  '2026-09-01', 'WEB', '2026-10-02 10:00:00+00'),
		 ('00000000-0000-7000-8000-000000000104', '` + a + `', 'TERMS',           true,  '2026-09-01', 'WEB', '2026-10-01 09:00:00+00'),
		 ('00000000-0000-7000-8000-000000000105', '` + b + `', 'MARKETING',       true,  '2026-09-01', 'WEB', '2026-10-03 10:00:00+00'),
		 ('00000000-0000-7000-8000-000000000106', '` + gone + `', 'PERSONALIZATION', true, '2026-09-01', 'WEB', '2026-10-04 10:00:00+00')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if code := republishConsents(ctx, cliConfig{Env: "dev", DatabaseURL: dbURL}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	rows, err := pool.Query(ctx, `SELECT aggregate_id::text, payload FROM outbox WHERE event_type = 'consent.changed' AND aggregate_type = 'user'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type answer struct {
		purpose eventsv1.ConsentPurpose
		granted bool
		at      string
	}
	got := map[string]answer{}
	for rows.Next() {
		var agg string
		var payload []byte
		if err := rows.Scan(&agg, &payload); err != nil {
			t.Fatal(err)
		}
		var ev eventsv1.ConsentChanged
		if err := proto.Unmarshal(payload, &ev); err != nil || ev.GetUserId() != agg {
			t.Fatalf("payload of %s: %v %v", agg, &ev, err)
		}
		got[agg+"/"+ev.GetPurpose().String()] = answer{ev.GetPurpose(), ev.GetGranted(), ev.GetOccurredAt().AsTime().UTC().Format("2006-01-02")}
	}
	want := map[string]answer{
		a + "/CONSENT_PURPOSE_PERSONALIZATION": {eventsv1.ConsentPurpose_CONSENT_PURPOSE_PERSONALIZATION, false, "2026-11-01"}, // the answer in force, at the time it was given
		a + "/CONSENT_PURPOSE_CHILD_DATA":      {eventsv1.ConsentPurpose_CONSENT_PURPOSE_CHILD_DATA, true, "2026-10-02"},
		b + "/CONSENT_PURPOSE_MARKETING":       {eventsv1.ConsentPurpose_CONSENT_PURPOSE_MARKETING, true, "2026-10-03"},
	}
	if len(got) != len(want) {
		t.Errorf("events %v, want %v", got, want)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %v, want %v", k, got[k], w)
		}
	}
}
