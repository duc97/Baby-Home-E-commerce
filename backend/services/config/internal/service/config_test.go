package service_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/service"
)

// fake is both stores over a few canned rows.
type fake struct {
	puts      []model.Put
	applied   []model.Applied
	versions  []model.VersionInfo
	gotBefore int64
	gotLimit  int32
	err       error
	creds     map[string]model.DeviceCredential
}

func (f *fake) RegisterDevice(_ context.Context, _ uuid.UUID, scopeID, deviceID string, hash []byte) error {
	if f.creds == nil {
		f.creds = map[string]model.DeviceCredential{}
	}
	f.creds[deviceID] = model.DeviceCredential{ScopeID: scopeID, TokenHash: hash}
	return f.err
}

func (f *fake) RevokeDevice(_ context.Context, _ uuid.UUID, deviceID string) error {
	c := f.creds[deviceID]
	c.Revoked = true
	f.creds[deviceID] = c
	return f.err
}

func (f *fake) Credential(_ context.Context, deviceID string) (model.DeviceCredential, error) {
	c, ok := f.creds[deviceID]
	if !ok && f.err == nil {
		return c, model.ErrNotFound
	}
	return c, f.err
}

func (f *fake) Put(_ context.Context, _ uuid.UUID, p model.Put) (int64, error) {
	f.puts = append(f.puts, p)
	return p.ExpectedVersion + 1, f.err
}

func (f *fake) Get(_ context.Context, scope string, v int64) (model.Config, error) {
	return model.Config{ScopeID: scope, Version: v}, f.err
}

func (f *fake) ListVersions(_ context.Context, _ string, before int64, limit int32) ([]model.VersionInfo, error) {
	f.gotBefore, f.gotLimit = before, limit
	var out []model.VersionInfo
	for _, v := range f.versions {
		if v.Version < before && len(out) < int(limit) {
			out = append(out, v)
		}
	}
	return out, f.err
}

func (f *fake) ScopeStatus(context.Context, string) (model.ScopeStatus, error) {
	return model.ScopeStatus{}, f.err
}

func (f *fake) Head(context.Context, string) (model.Head, error) {
	return model.Head{Version: 1}, f.err
}

func (f *fake) ReportApplied(_ context.Context, a model.Applied) error {
	f.applied = append(f.applied, a)
	return f.err
}

func TestAPayloadMustBeOneJSONObjectOfAKnownSchemaAndSize(t *testing.T) {
	big := `{"k":"` + strings.Repeat("x", model.MaxPayload) + `"}`
	for _, tc := range []struct {
		name    string
		schema  int32
		payload string
		ok      bool
	}{
		{"an object", 1, `{"fps": 10, "zones": [{"x": 1}]}`, true},
		{"an empty object", 1, `{}`, true},
		{"an array", 1, `[]`, false},
		{"null", 1, `null`, false},
		{"a string", 1, `"x"`, false},
		{"a number", 1, `3`, false},
		{"not JSON", 1, `{fps`, false},
		{"two values", 1, `{} {}`, false},
		{"empty", 1, ``, false},
		{"over 256 KiB", 1, big, false},
		{"schema 0", 0, `{}`, false},
		{"a schema this build does not know", 2, `{}`, false},
		{"a negative schema", -1, `{}`, false},
	} {
		err := service.ValidatePayload(tc.schema, []byte(tc.payload))
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, model.ErrInvalidArgument)) {
			t.Errorf("%s: %v, want ok=%v and an invalid-argument error", tc.name, err, tc.ok)
		}
	}
	if service.MaxSchemaVersion() != 1 {
		t.Errorf("highest schema %d", service.MaxSchemaVersion())
	}
}

func TestAWriteIsCheckedBeforeItReachesTheStore(t *testing.T) {
	f := &fake{}
	a := service.NewAdmin(f)
	ctx, actor := context.Background(), uuid.New()
	ok := model.Put{ScopeID: "site-a", ExpectedVersion: 2, SchemaVersion: 1, Payload: []byte(`{}`), Comment: "c"}
	if v, err := a.Put(ctx, actor, ok); err != nil || v != 3 || len(f.puts) != 1 {
		t.Fatalf("%d, %v", v, err)
	}
	for name, mut := range map[string]func(*model.Put){
		"a scope with a capital":     func(p *model.Put) { p.ScopeID = "Site-A" },
		"an empty scope":             func(p *model.Put) { p.ScopeID = "" },
		"a scope that is too long":   func(p *model.Put) { p.ScopeID = strings.Repeat("a", 64) },
		"a negative expected":        func(p *model.Put) { p.ExpectedVersion = -1 },
		"a comment over 500":         func(p *model.Put) { p.Comment = strings.Repeat("é", 501) },
		"a payload that is an array": func(p *model.Put) { p.Payload = []byte(`[]`) },
		"an unknown schema":          func(p *model.Put) { p.SchemaVersion = 9 },
	} {
		p := ok
		mut(&p)
		if _, err := a.Put(ctx, actor, p); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.puts) != 1 {
		t.Errorf("%d refused writes reached the store", len(f.puts)-1)
	}
	p := ok
	p.Comment = strings.Repeat("é", 500) // 500 characters, 1000 bytes: the limit counts characters
	if _, err := a.Put(ctx, actor, p); err != nil {
		t.Errorf("a 500-character comment: %v", err)
	}
	f.err = model.ErrVersionConflict
	if _, err := a.Put(ctx, actor, ok); !errors.Is(err, model.ErrVersionConflict) {
		t.Errorf("the store's refusal must come through: %v", err)
	}
}

func TestTheHistoryPagesWithAKeysetToken(t *testing.T) {
	f := &fake{}
	for v := int64(5); v >= 1; v-- {
		f.versions = append(f.versions, model.VersionInfo{Version: v, CreatedAt: time.Unix(v, 0)})
	}
	a := service.NewAdmin(f)
	ctx := context.Background()
	vs, next, err := a.ListVersions(ctx, "site-a", 2, "")
	if err != nil || len(vs) != 2 || vs[0].Version != 5 || next != "4" || f.gotLimit != 3 {
		t.Fatalf("page 1: %+v %q %v (limit asked %d)", vs, next, err, f.gotLimit)
	}
	vs, next, err = a.ListVersions(ctx, "site-a", 2, next)
	if err != nil || len(vs) != 2 || vs[0].Version != 3 || next != "2" {
		t.Fatalf("page 2: %+v %q %v", vs, next, err)
	}
	vs, next, err = a.ListVersions(ctx, "site-a", 2, next)
	if err != nil || len(vs) != 1 || vs[0].Version != 1 || next != "" {
		t.Fatalf("last page: %+v %q %v", vs, next, err)
	}
	if _, _, err := a.ListVersions(ctx, "site-a", 0, ""); err != nil || f.gotLimit != 51 {
		t.Errorf("the default page is 50 (+1 to see a next page): limit %d, %v", f.gotLimit, err)
	}
	for name, tc := range map[string]struct {
		scope string
		size  int32
		token string
	}{"a bad scope": {"X", 10, ""}, "a negative size": {"site-a", -1, ""}, "a size over 100": {"site-a", 101, ""}, "a token that is not a version": {"site-a", 10, "abc"}, "a token of 0": {"site-a", 10, "0"}} {
		if _, _, err := a.ListVersions(ctx, tc.scope, tc.size, tc.token); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestReadsCheckTheirArguments(t *testing.T) {
	f := &fake{}
	a, d := service.NewAdmin(f), service.NewDevice(f)
	ctx := context.Background()
	if c, err := a.Get(ctx, "site-a", 0); err != nil || c.Version != 0 {
		t.Errorf("admin current: %+v, %v", c, err)
	}
	if _, err := d.Get(ctx, "site-a", 3); err != nil {
		t.Errorf("device version 3: %v", err)
	}
	if _, err := a.Get(ctx, "site-a", -1); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("admin negative version: %v", err)
	}
	if _, err := d.Get(ctx, "", 0); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("device empty scope: %v", err)
	}
	if _, err := d.Head(ctx, "A"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("device bad scope: %v", err)
	}
	if h, err := d.Head(ctx, "site-a"); err != nil || h.Version != 1 {
		t.Errorf("head: %+v, %v", h, err)
	}
	if _, err := a.ScopeStatus(ctx, "A"); !errors.Is(err, model.ErrInvalidArgument) {
		t.Errorf("status bad scope: %v", err)
	}
	if _, err := a.ScopeStatus(ctx, "site-a"); err != nil {
		t.Errorf("status: %v", err)
	}
}

func TestAReportIsCheckedAndALongErrorIsCutNotRefused(t *testing.T) {
	f := &fake{}
	d := service.NewDevice(f)
	ctx := context.Background()
	ok := model.Applied{DeviceID: "cam-1", ScopeID: "site-a", Version: 2, SchemaMax: 1, Status: model.StatusRejected, Error: "bad roi"}
	if err := d.ReportApplied(ctx, ok); err != nil || len(f.applied) != 1 {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*model.Applied){
		"a bad device id": func(a *model.Applied) { a.DeviceID = "Cam 1" },
		"a bad scope id":  func(a *model.Applied) { a.ScopeID = "" },
		"version 0":       func(a *model.Applied) { a.Version = 0 },
		"schema_max 0":    func(a *model.Applied) { a.SchemaMax = 0 },
		"no status":       func(a *model.Applied) { a.Status = "" },
		"an unknown one":  func(a *model.Applied) { a.Status = "ok" },
	} {
		a := ok
		mut(&a)
		if err := d.ReportApplied(ctx, a); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.applied) != 1 {
		t.Errorf("%d refused reports reached the store", len(f.applied)-1)
	}
	long := ok
	long.Error = strings.Repeat("é", 600)
	if err := d.ReportApplied(ctx, long); err != nil {
		t.Fatal(err)
	}
	if got := f.applied[len(f.applied)-1].Error; len([]rune(got)) != model.MaxError || !strings.HasPrefix(got, "éé") {
		t.Errorf("the error was %d characters, want it cut to %d", len([]rune(got)), model.MaxError)
	}
}

func TestIDsAndStatuses(t *testing.T) {
	for id, ok := range map[string]bool{"a": true, "site-a_1": true, "0abc": true, "": false, "-a": false, "_a": false, "A": false, "a b": false, "é": false, strings.Repeat("a", 63): true, strings.Repeat("a", 64): false} {
		if model.ValidID(id) != ok {
			t.Errorf("ValidID(%q) = %v", id, !ok)
		}
	}
	if !model.ValidStatus(model.StatusApplied) || !model.ValidStatus(model.StatusRejected) || !model.ValidStatus(model.StatusPendingRestart) || model.ValidStatus("") {
		t.Error("ValidStatus")
	}
	if (&model.Reason{Kind: model.ErrNotFound, Code: "X"}).Error() != "X" || !errors.Is(model.ErrVersionConflict, model.ErrFailedPrecondition) {
		t.Error("Reason")
	}
}

// The token is 32 random bytes, only its SHA-256 is handed to the store, and a device id or scope id the database
// would refuse is refused first.
func TestARegisteredDeviceGetsAFreshTokenAndOnlyItsHashIsKept(t *testing.T) {
	f := &fake{}
	a := service.NewAdmin(f)
	ctx := context.Background()
	t1, err := a.RegisterDevice(ctx, uuid.New(), "site-a", "cam-1")
	if err != nil {
		t.Fatal(err)
	}
	t2, _ := a.RegisterDevice(ctx, uuid.New(), "site-a", "cam-2")
	if len(t1) != 43 || t1 == t2 { // 32 bytes in unpadded base64url
		t.Errorf("tokens %q, %q", t1, t2)
	}
	if h := sha256.Sum256([]byte(t1)); string(f.creds["cam-1"].TokenHash) != string(h[:]) {
		t.Error("the store was not given the SHA-256 of the token")
	}
	for _, tc := range []struct{ scope, device string }{{"Site-A", "cam-1"}, {"site-a", "Cam 1"}, {"site-a", ""}, {"", "cam-1"}} {
		if _, err := a.RegisterDevice(ctx, uuid.New(), tc.scope, tc.device); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	if err := a.RevokeDevice(ctx, uuid.New(), "Not An Id"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a bad id on revoke: %v", err)
	}
}

// Unknown, revoked, wrong and malformed are one answer; a store failure is an error, never a success.
func TestADeviceIsAuthenticatedByItsOwnLiveTokenOnly(t *testing.T) {
	f := &fake{}
	a, d := service.NewAdmin(f), service.NewDevice(f)
	ctx := context.Background()
	tok, _ := a.RegisterDevice(ctx, uuid.New(), "site-a", "cam-1")
	other, _ := a.RegisterDevice(ctx, uuid.New(), "site-b", "cam-2")
	if scope, err := d.Authenticate(ctx, "cam-1", tok); err != nil || scope != "site-a" {
		t.Fatalf("%q, %v", scope, err)
	}
	for name, tc := range map[string][2]string{"a wrong token": {"cam-1", "x" + tok[1:]}, "another device's token": {"cam-1", other},
		"an unknown device": {"cam-9", tok}, "no token": {"cam-1", ""}, "a bad id": {"CAM 1", tok}} {
		if _, err := d.Authenticate(ctx, tc[0], tc[1]); !errors.Is(err, model.ErrUnauthenticated) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_ = a.RevokeDevice(ctx, uuid.New(), "cam-1")
	if _, err := d.Authenticate(ctx, "cam-1", tok); !errors.Is(err, model.ErrUnauthenticated) {
		t.Errorf("a revoked device: %v", err)
	}
	f.err = errors.New("connection refused")
	if scope, err := d.Authenticate(ctx, "cam-2", other); err == nil || errors.Is(err, model.ErrUnauthenticated) || scope != "" {
		t.Errorf("a store failure: %q, %v", scope, err)
	}
}
