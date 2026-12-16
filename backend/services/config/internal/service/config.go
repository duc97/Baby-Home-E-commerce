// Package service holds config's use cases. It checks what the database cannot say in a message the caller can act on;
// the database's own CHECKs stay the last net.
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
)

const (
	defaultPage = 50
	maxPage     = 100
)

// AdminStore is the staff side of the database (repository.Config). A write is one transaction: the head, the version
// row, the config.changed event and the audit row.
type AdminStore interface {
	Put(ctx context.Context, actor uuid.UUID, p model.Put) (int64, error)
	Get(ctx context.Context, scopeID string, version int64) (model.Config, error)
	ListVersions(ctx context.Context, scopeID string, before int64, limit int32) ([]model.VersionInfo, error)
	ScopeStatus(ctx context.Context, scopeID string) (model.ScopeStatus, error)
	RegisterDevice(ctx context.Context, actor uuid.UUID, scopeID, deviceID string, tokenHash []byte) error
	RevokeDevice(ctx context.Context, actor uuid.UUID, deviceID string) error
}

// DeviceStore is the device side of the database (repository.Config).
type DeviceStore interface {
	Head(ctx context.Context, scopeID string) (model.Head, error)
	Get(ctx context.Context, scopeID string, version int64) (model.Config, error)
	ReportApplied(ctx context.Context, a model.Applied) error
	Credential(ctx context.Context, deviceID string) (model.DeviceCredential, error)
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", model.ErrInvalidArgument, fmt.Sprintf(format, a...))
}

func checkScope(id string) error {
	if !model.ValidID(id) {
		return bad("scope_id must be lowercase letters, digits, - or _, starting with a letter or digit, at most 63 characters")
	}
	return nil
}

// Admin is what an operator may do.
type Admin struct{ store AdminStore }

// NewAdmin returns the use cases over the store.
func NewAdmin(store AdminStore) *Admin { return &Admin{store: store} }

// Put writes the next version of a scope and returns its number.
func (a *Admin) Put(ctx context.Context, actor uuid.UUID, p model.Put) (int64, error) {
	switch {
	case checkScope(p.ScopeID) != nil:
		return 0, checkScope(p.ScopeID)
	case p.ExpectedVersion < 0:
		return 0, bad("expected_version must be 0 (a first write) or the version you read")
	case utf8.RuneCountInString(p.Comment) > model.MaxComment:
		return 0, bad("comment must be at most %d characters", model.MaxComment)
	}
	if err := ValidatePayload(p.SchemaVersion, p.Payload); err != nil {
		return 0, err
	}
	return a.store.Put(ctx, actor, p)
}

// Get returns one version of a scope; version 0 is the current one.
func (a *Admin) Get(ctx context.Context, scopeID string, version int64) (model.Config, error) {
	return get(ctx, a.store.Get, scopeID, version)
}

// ListVersions returns the history of a scope, newest first, and the token of the next page ("" at the end).
func (a *Admin) ListVersions(ctx context.Context, scopeID string, size int32, token string) ([]model.VersionInfo, string, error) {
	if err := checkScope(scopeID); err != nil {
		return nil, "", err
	}
	switch {
	case size < 0 || size > maxPage:
		return nil, "", bad("page_size must be 1-%d", maxPage)
	case size == 0:
		size = defaultPage
	}
	before := int64(1<<63 - 1)
	if token != "" {
		v, err := strconv.ParseInt(token, 10, 64)
		if err != nil || v < 1 {
			return nil, "", bad("page_token is not one this service gave")
		}
		before = v
	}
	vs, err := a.store.ListVersions(ctx, scopeID, before, size+1) // one more tells whether there is a next page
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(vs) > int(size) {
		vs = vs[:size]
		next = strconv.FormatInt(vs[len(vs)-1].Version, 10)
	}
	return vs, next, nil
}

// ScopeStatus returns the head against what each device reports.
func (a *Admin) ScopeStatus(ctx context.Context, scopeID string) (model.ScopeStatus, error) {
	if err := checkScope(scopeID); err != nil {
		return model.ScopeStatus{}, err
	}
	return a.store.ScopeStatus(ctx, scopeID)
}

// hashToken is what is stored of a token. A fast hash is enough: the token is 32 random bytes, not a password.
func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// RegisterDevice makes the credential of a device for one scope and returns its token, which exists nowhere else.
func (a *Admin) RegisterDevice(ctx context.Context, actor uuid.UUID, scopeID, deviceID string) (string, error) {
	if err := checkScope(scopeID); err != nil {
		return "", err
	}
	if !model.ValidID(deviceID) {
		return "", bad("device_id must be lowercase letters, digits, - or _, starting with a letter or digit, at most 63 characters")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := a.store.RegisterDevice(ctx, actor, scopeID, deviceID, hashToken(token)); err != nil {
		return "", err
	}
	return token, nil
}

// RevokeDevice ends the credential of a device; NOT_FOUND when it is unknown or already revoked.
func (a *Admin) RevokeDevice(ctx context.Context, actor uuid.UUID, deviceID string) error {
	if !model.ValidID(deviceID) {
		return model.ErrNotFound
	}
	return a.store.RevokeDevice(ctx, actor, deviceID)
}

// Device is what an edge device may do.
type Device struct{ store DeviceStore }

// NewDevice returns the use cases over the store.
func NewDevice(store DeviceStore) *Device { return &Device{store: store} }

// Authenticate returns the scope a device is bound to when the token is its own and live. Unknown, revoked, malformed
// and wrong are the same ErrUnauthenticated, and an unknown device is compared against zeros all the same, so neither the
// answer nor its time says which one it was. A database failure is returned as it is: never a success.
func (d *Device) Authenticate(ctx context.Context, deviceID, token string) (string, error) {
	if !model.ValidID(deviceID) || token == "" {
		return "", model.ErrUnauthenticated
	}
	c, err := d.store.Credential(ctx, deviceID)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return "", err
	}
	want := c.TokenHash
	if len(want) != sha256.Size {
		want = make([]byte, sha256.Size)
	}
	if subtle.ConstantTimeCompare(hashToken(token), want) != 1 || err != nil || c.Revoked {
		return "", model.ErrUnauthenticated
	}
	return c.ScopeID, nil
}

// Head returns the current version of a scope, without its payload.
func (d *Device) Head(ctx context.Context, scopeID string) (model.Head, error) {
	if err := checkScope(scopeID); err != nil {
		return model.Head{}, err
	}
	return d.store.Head(ctx, scopeID)
}

// Get returns one version of a scope; version 0 is the current one.
func (d *Device) Get(ctx context.Context, scopeID string, version int64) (model.Config, error) {
	return get(ctx, d.store.Get, scopeID, version)
}

// ReportApplied records the latest state of a device for a scope. A longer error than the column takes is cut: a device
// that cannot say why it failed must still be able to say that it did.
func (d *Device) ReportApplied(ctx context.Context, a model.Applied) error {
	switch {
	case !model.ValidID(a.DeviceID):
		return bad("device_id must be lowercase letters, digits, - or _, starting with a letter or digit, at most 63 characters")
	case checkScope(a.ScopeID) != nil:
		return checkScope(a.ScopeID)
	case a.Version < 1:
		return bad("version must be at least 1")
	case a.SchemaMax < 1:
		return bad("schema_max must be at least 1")
	case !model.ValidStatus(a.Status):
		return bad("status must be applied, rejected or pending_restart")
	}
	if utf8.RuneCountInString(a.Error) > model.MaxError {
		a.Error = string([]rune(a.Error)[:model.MaxError])
	}
	return d.store.ReportApplied(ctx, a)
}

func get(ctx context.Context, fn func(context.Context, string, int64) (model.Config, error), scopeID string, version int64) (model.Config, error) {
	if err := checkScope(scopeID); err != nil {
		return model.Config{}, err
	}
	if version < 0 {
		return model.Config{}, bad("version must be 0 (the current one) or a version of the scope")
	}
	return fn(ctx, scopeID, version)
}

// A validator checks a payload that is already known to be a JSON object, for one schema version.
type validator func(obj map[string]json.RawMessage) error

// validators is the registry of schema versions. A new version is ADDITIVE: new optional keys with defaults, so every
// older payload still validates and an emergency rollback is never refused.
//
// Credentials: a key that holds one (an RTSP or camera password, a token) must be typed as {"secretRef": "<name>"} by
// its validator, and the validator refuses any other shape. Schema 1 has no such key yet, so there is nothing to
// enforce; no heuristic scan of values is done, it would be wrong both ways.
var validators = map[int32]validator{
	1: func(map[string]json.RawMessage) error { return nil },
}

// MaxSchemaVersion is the highest schema version this build knows.
func MaxSchemaVersion() int32 {
	var m int32
	for v := range validators {
		m = max(m, v)
	}
	return m
}

// ValidatePayload checks the schema version, the size, that the payload is one JSON object, and the schema's own rules.
func ValidatePayload(schemaVersion int32, payload []byte) error {
	check, ok := validators[schemaVersion]
	if !ok {
		return bad("schema_version %d is not known (1-%d)", schemaVersion, MaxSchemaVersion())
	}
	if len(payload) == 0 || len(payload) > model.MaxPayload {
		return bad("payload must be 1 byte to %d KiB", model.MaxPayload>>10)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(payload, &obj); err != nil || obj == nil {
		return bad("payload must be one JSON object")
	}
	return check(obj)
}
