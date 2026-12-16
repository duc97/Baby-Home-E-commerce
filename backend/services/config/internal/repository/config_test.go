package repository_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres/pgtest"
	configchangedv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/repository"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/service"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/migrations"
)

type fx struct {
	t    *testing.T
	repo *repository.Config
	pool *pgxpool.Pool
}

func newFx(t *testing.T) *fx {
	t.Helper()
	pool, err := postgres.Open(context.Background(), pgtest.Start(t, "../../../../../infra/postgres/init/02-service-databases.sh", "config", migrations.FS), postgres.Options{MaxConns: 16})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return &fx{t: t, repo: repository.New(pool), pool: pool}
}

func (f *fx) count(sql string, args ...any) (n int) {
	f.t.Helper()
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func put(scope string, expected int64, payload string) model.Put {
	return model.Put{ScopeID: scope, ExpectedVersion: expected, SchemaVersion: 1, Payload: []byte(payload), Comment: "c"}
}

// A scope's first write is version 1 on expected 0, every later one needs the version the operator read, and the head
// answers with the last. Each write leaves its event and its audit row.
func TestAScopeGoesFromItsFirstWriteToTheNextAndTheHeadFollows(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	if _, err := f.repo.Head(ctx, "site-a"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("a scope with no config has no head: %v", err)
	}
	if _, err := f.repo.Get(ctx, "site-a", 0); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("nor a current version: %v", err)
	}
	if v, err := f.repo.Put(ctx, actor, put("site-a", 0, `{"fps":10}`)); err != nil || v != 1 {
		t.Fatalf("first write: %d, %v", v, err)
	}
	if v, err := f.repo.Put(ctx, actor, put("site-a", 1, `{"fps":15}`)); err != nil || v != 2 {
		t.Fatalf("second write: %d, %v", v, err)
	}
	h, err := f.repo.Head(ctx, "site-a")
	if err != nil || h.Version != 2 || h.SchemaVersion != 1 {
		t.Fatalf("head %+v, %v", h, err)
	}
	cur, err := f.repo.Get(ctx, "site-a", 0)
	if err != nil || cur.Version != 2 || string(cur.Payload) != `{"fps": 15}` || cur.CreatedBy != actor.String() || cur.Comment != "c" {
		t.Fatalf("current %+v, %v", cur, err)
	}
	if old, err := f.repo.Get(ctx, "site-a", 1); err != nil || string(old.Payload) != `{"fps": 10}` {
		t.Fatalf("version 1 %+v, %v", old, err)
	}
	if _, err := f.repo.Get(ctx, "site-a", 9); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("a version that never existed: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'config.put' AND entity_id = 'site-a' AND actor_user_id = $1`, actor); n != 2 {
		t.Errorf("%d audit rows, want 2", n)
	}

	// The event of version 2: type, aggregate, and the version only.
	var typ, agg string
	var payload []byte
	if err := f.pool.QueryRow(ctx, `SELECT event_type, aggregate_type, payload FROM outbox ORDER BY id DESC LIMIT 1`).Scan(&typ, &agg, &payload); err != nil {
		t.Fatal(err)
	}
	var ev configchangedv1.ConfigChanged
	if err := proto.Unmarshal(payload, &ev); err != nil || typ != "config.changed" || agg != "config_scope" || ev.GetScopeId() != "site-a" || ev.GetVersion() != 2 || ev.GetSchemaVersion() != 1 || ev.GetEventId() == "" {
		t.Errorf("event %s %s %+v, %v", typ, agg, &ev, err)
	}
	if strings.Contains(string(payload), "fps") {
		t.Error("the event must carry the version only, never the payload")
	}
}

// Two operators who read the same version cannot both write: exactly one wins and every loser is told VERSION_CONFLICT,
// never a database error. The same holds for two first writers.
func TestOnlyOneOfSeveralConcurrentWritersWinsAndTheOthersGetAVersionConflict(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	race := func(scope string, expected int64) (wins int) {
		const writers = 10
		var wg sync.WaitGroup
		results := make(chan error, writers)
		for range writers {
			wg.Go(func() {
				_, err := f.repo.Put(ctx, uuid.New(), put(scope, expected, `{"k":1}`))
				results <- err
			})
		}
		wg.Wait()
		close(results)
		for err := range results {
			switch {
			case err == nil:
				wins++
			case !errors.Is(err, model.ErrVersionConflict):
				t.Errorf("a loser must get VERSION_CONFLICT, got %v", err)
			}
		}
		return wins
	}
	if w := race("site-a", 0); w != 1 {
		t.Fatalf("%d first writers won, want 1", w)
	}
	if w := race("site-a", 1); w != 1 {
		t.Fatalf("%d writers of version 2 won, want 1", w)
	}
	if h, _ := f.repo.Head(ctx, "site-a"); h.Version != 2 {
		t.Errorf("head %d, want 2", h.Version)
	}
	// One version row, one event and one audit row per win: the losers left nothing.
	if v, o, a := f.count(`SELECT count(*) FROM config_versions`), f.count(`SELECT count(*) FROM outbox`), f.count(`SELECT count(*) FROM admin_audit_log`); v != 2 || o != 2 || a != 2 {
		t.Errorf("%d versions, %d events, %d audit rows, want 2 each", v, o, a)
	}
	// A write on a version the scope never had, or a second first write, conflicts too.
	if _, err := f.repo.Put(ctx, uuid.New(), put("site-a", 7, `{}`)); !errors.Is(err, model.ErrVersionConflict) {
		t.Errorf("stale expected version: %v", err)
	}
	if _, err := f.repo.Put(ctx, uuid.New(), put("site-new", 3, `{}`)); !errors.Is(err, model.ErrVersionConflict) {
		t.Errorf("expected version on a scope with no head: %v", err)
	}
}

// When the transaction fails after the head moved, nothing stays: not the head, not the version, not the event, not the audit row.
func TestAFailedWriteLeavesNothingBehind(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	if _, err := f.repo.Put(ctx, actor, put("site-a", 0, `{"k":1}`)); err != nil {
		t.Fatal(err)
	}
	// Over the column's 1 MiB CHECK: the service refuses it earlier, this is the last net.
	_, err := f.repo.Put(ctx, actor, put("site-a", 1, `{"k":"`+strings.Repeat("x", 1_100_000)+`"}`))
	if !errors.Is(err, model.ErrInvalidArgument) {
		t.Fatalf("want ErrInvalidArgument, got %v", err)
	}
	if h, _ := f.repo.Head(ctx, "site-a"); h.Version != 1 {
		t.Errorf("head %d: the failed write must not move it", h.Version)
	}
	if v, o, a := f.count(`SELECT count(*) FROM config_versions`), f.count(`SELECT count(*) FROM outbox`), f.count(`SELECT count(*) FROM admin_audit_log`); v != 1 || o != 1 || a != 1 {
		t.Errorf("%d versions, %d events, %d audit rows, want 1 each", v, o, a)
	}
}

// A version is history: the runtime role cannot rewrite or remove it.
func TestTheRuntimeRoleCannotRewriteOrRemoveAVersion(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	if _, err := f.repo.Put(ctx, uuid.New(), put("site-a", 0, `{}`)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE config_versions SET comment = 'x'`, `DELETE FROM config_versions`, `DELETE FROM config_heads`, `UPDATE admin_audit_log SET action = 'x'`} {
		_, err := f.pool.Exec(ctx, q)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "42501" {
			t.Errorf("%s: %v, want SQLSTATE 42501", q, err)
		}
	}
}

func TestTheHistoryIsListedNewestFirstOneKeysetPageAtATime(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	for i := range 5 {
		if _, err := f.repo.Put(ctx, actor, put("site-a", int64(i), `{}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.repo.Put(ctx, actor, put("site-b", 0, `{}`)); err != nil {
		t.Fatal(err)
	}
	vs, err := f.repo.ListVersions(ctx, "site-a", 1<<62, 2)
	if err != nil || len(vs) != 2 || vs[0].Version != 5 || vs[1].Version != 4 || vs[0].CreatedBy != actor.String() {
		t.Fatalf("page 1: %+v, %v", vs, err)
	}
	vs, err = f.repo.ListVersions(ctx, "site-a", 4, 10)
	if err != nil || len(vs) != 3 || vs[0].Version != 3 || vs[2].Version != 1 {
		t.Fatalf("page 2: %+v, %v", vs, err)
	}
	if vs, err = f.repo.ListVersions(ctx, "nobody", 1<<62, 10); err != nil || len(vs) != 0 {
		t.Errorf("an unknown scope has an empty history: %+v, %v", vs, err)
	}
}

// A device's report is its latest state: the last one wins, per (device, scope). "Saved" is not "applied": the status
// shows what each device runs against the head. A report on a version that does not exist is refused.
func TestADevicesLatestReportWinsAndTheStatusShowsEachDevice(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	for i := range 2 {
		if _, err := f.repo.Put(ctx, actor, put("site-a", int64(i), `{}`)); err != nil {
			t.Fatal(err)
		}
	}
	rep := func(dev string, v int64, status, e string) error {
		return f.repo.ReportApplied(ctx, model.Applied{DeviceID: dev, ScopeID: "site-a", Version: v, SchemaMax: 1, Status: status, Error: e})
	}
	if err := rep("cam-2", 1, model.StatusApplied, ""); err != nil {
		t.Fatal(err)
	}
	if err := rep("cam-1", 2, model.StatusRejected, "bad roi"); err != nil {
		t.Fatal(err)
	}
	if err := rep("cam-1", 2, model.StatusApplied, ""); err != nil { // overwrites the rejection
		t.Fatal(err)
	}
	st, err := f.repo.ScopeStatus(ctx, "site-a")
	if err != nil || st.Head.Version != 2 || len(st.Devices) != 2 {
		t.Fatalf("%+v, %v", st, err)
	}
	if d := st.Devices[0]; d.DeviceID != "cam-1" || d.Version != 2 || d.Status != model.StatusApplied || d.Error != "" || d.ReportedAt.IsZero() {
		t.Errorf("cam-1 %+v", d)
	}
	if d := st.Devices[1]; d.DeviceID != "cam-2" || d.Version != 1 {
		t.Errorf("cam-2 (behind the head) %+v", d)
	}
	if err := rep("cam-1", 9, model.StatusApplied, ""); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("a version the scope never had: %v", err)
	}
	if _, err := f.repo.ScopeStatus(ctx, "nobody"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a scope with no config: %v", err)
	}
}

// A write whose schema_version is above what the lowest device of the scope reports is refused with a reason the operator
// can act on, and moves nothing.
func TestAWriteAboveTheSchemaTheScopesDevicesUnderstandIsRefused(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	if _, err := f.repo.Put(ctx, actor, put("site-a", 0, `{}`)); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.RegisterDevice(ctx, actor, "site-a", "cam-1", make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.ReportApplied(ctx, model.Applied{DeviceID: "cam-1", ScopeID: "site-a", Version: 1, SchemaMax: 1, Status: model.StatusApplied}); err != nil {
		t.Fatal(err)
	}
	p := put("site-a", 1, `{}`)
	p.SchemaVersion = 2
	if _, err := f.repo.Put(ctx, actor, p); !errors.Is(err, model.ErrSchemaTooNew) {
		t.Fatalf("want SCHEMA_TOO_NEW, got %v", err)
	}
	if h, _ := f.repo.Head(ctx, "site-a"); h.Version != 1 {
		t.Errorf("head %d: a refused write must not move it", h.Version)
	}
	if err := f.repo.ReportApplied(ctx, model.Applied{DeviceID: "cam-1", ScopeID: "site-a", Version: 1, SchemaMax: 2, Status: model.StatusApplied}); err != nil { // the device was upgraded
		t.Fatal(err)
	}
	if _, err := f.repo.Put(ctx, actor, p); err != nil {
		t.Errorf("once every device understands schema 2: %v", err)
	}
}

// A revoked device's old report must not hold the scope back on schema 1 forever.
func TestARevokedDeviceNoLongerBlocksANewSchema(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	if _, err := f.repo.Put(ctx, actor, put("site-a", 0, `{}`)); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.RegisterDevice(ctx, actor, "site-a", "cam-1", make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.ReportApplied(ctx, model.Applied{DeviceID: "cam-1", ScopeID: "site-a", Version: 1, SchemaMax: 1, Status: model.StatusApplied}); err != nil {
		t.Fatal(err)
	}
	p := put("site-a", 1, `{}`)
	p.SchemaVersion = 2
	if _, err := f.repo.Put(ctx, actor, p); !errors.Is(err, model.ErrSchemaTooNew) {
		t.Fatalf("a live device on schema 1: want SCHEMA_TOO_NEW, got %v", err)
	}
	if err := f.repo.RevokeDevice(ctx, actor, "cam-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.Put(ctx, actor, p); err != nil {
		t.Errorf("after the device was revoked: %v", err)
	}
}

// A device's whole life against a real database, through the use cases: register, authenticate, revoke. The token is
// returned once and appears nowhere in the database; the audit log names the actor and the scope, never the token.
func TestADeviceCredentialIsBoundToItsScopeAndRevocationEndsIt(t *testing.T) {
	f := newFx(t)
	ctx, actor := context.Background(), uuid.New()
	admin, dev := service.NewAdmin(f.repo), service.NewDevice(f.repo)
	tokA, err := admin.RegisterDevice(ctx, actor, "site-a", "cam-1")
	if err != nil {
		t.Fatal(err)
	}
	tokB, _ := admin.RegisterDevice(ctx, actor, "site-b", "cam-2")

	for _, tc := range []struct {
		name, id, token, scope string
		err                    error
	}{
		{"its own token", "cam-1", tokA, "site-a", nil},
		{"the other scope's device", "cam-2", tokB, "site-b", nil},
		{"a wrong token", "cam-1", tokB, "", model.ErrUnauthenticated},
		{"an unknown device", "cam-9", tokA, "", model.ErrUnauthenticated},
		{"no token", "cam-1", "", "", model.ErrUnauthenticated},
	} {
		if scope, err := dev.Authenticate(ctx, tc.id, tc.token); scope != tc.scope || !errors.Is(err, tc.err) {
			t.Errorf("%s: %q, %v", tc.name, scope, err)
		}
	}

	// The same id twice, for the same scope or another one: refused, and the first credential is untouched.
	for _, scope := range []string{"site-a", "site-b"} {
		if _, err := admin.RegisterDevice(ctx, actor, scope, "cam-1"); !errors.Is(err, model.ErrDeviceExists) {
			t.Errorf("register again for %s: %v", scope, err)
		}
	}
	if s, err := dev.Authenticate(ctx, "cam-1", tokA); s != "site-a" || err != nil {
		t.Errorf("the first credential after a refused register: %q, %v", s, err)
	}

	if err := admin.RevokeDevice(ctx, actor, "cam-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.Authenticate(ctx, "cam-1", tokA); !errors.Is(err, model.ErrUnauthenticated) {
		t.Errorf("a revoked device: %v", err)
	}
	if _, err := admin.RegisterDevice(ctx, actor, "site-a", "cam-1"); !errors.Is(err, model.ErrDeviceExists) {
		t.Errorf("a revoked id is not reusable: %v", err)
	}
	for _, id := range []string{"cam-1", "cam-9"} { // already revoked, never registered
		if err := admin.RevokeDevice(ctx, actor, id); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("revoke %s: %v", id, err)
		}
	}
	if s, err := dev.Authenticate(ctx, "cam-2", tokB); s != "site-b" || err != nil {
		t.Errorf("revoking one device touched another: %q, %v", s, err)
	}

	// Two registers and one revoke are three audit rows (the refused and the repeated ones left none); no token anywhere.
	if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE action LIKE 'config.device_%' AND actor_user_id = $1`, actor); n != 3 {
		t.Errorf("%d audit rows, want 3", n)
	}
	for _, tok := range []string{tokA, tokB} {
		if n := f.count(`SELECT count(*) FROM admin_audit_log WHERE coalesce(before::text, '') || coalesce(after::text, '') LIKE '%' || $1 || '%'`, tok); n != 0 {
			t.Error("a token is in the audit log")
		}
		if n := f.count(`SELECT count(*) FROM config_devices WHERE encode(token_hash, 'escape') = $1`, tok); n != 0 {
			t.Error("a token is stored in clear")
		}
	}
	if n := f.count(`SELECT count(*) FROM outbox`); n != 0 {
		t.Errorf("%d events: a device credential is no config change", n)
	}
}

// The runtime role may add a device and set revoked_at, nothing else: a stolen connection cannot swap a token or erase a device.
func TestTheRuntimeRoleCannotRewriteOrRemoveADeviceCredential(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	if _, err := service.NewAdmin(f.repo).RegisterDevice(ctx, uuid.New(), "site-a", "cam-1"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE config_devices SET token_hash = '\x` + strings.Repeat("11", 32) + `'`, `UPDATE config_devices SET scope_id = 'site-b'`, `DELETE FROM config_devices`} {
		_, err := f.pool.Exec(ctx, q)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "42501" {
			t.Errorf("%s: %v, want SQLSTATE 42501", q, err)
		}
	}
}

// A database that cannot answer is an error: the device is neither let in nor told its credential is wrong.
func TestADatabaseFailureIsNotAnAuthenticationAnswer(t *testing.T) {
	f := newFx(t)
	f.pool.Close()
	if s, err := service.NewDevice(f.repo).Authenticate(context.Background(), "cam-1", "token"); err == nil || errors.Is(err, model.ErrUnauthenticated) || s != "" {
		t.Errorf("%q, %v", s, err)
	}
}
