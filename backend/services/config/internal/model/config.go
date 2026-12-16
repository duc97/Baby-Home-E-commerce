// Package model holds config's domain types and rules. It depends on nothing but the standard library.
package model

import (
	"errors"
	"regexp"
	"time"
)

// Kinds of error the handler maps to a transport code.
var (
	ErrNotFound           = errors.New("not found")
	ErrInvalidArgument    = errors.New("invalid argument")
	ErrFailedPrecondition = errors.New("failed precondition")
	ErrUnauthenticated    = errors.New("unauthenticated")
)

// Reason is a refusal with a code the operator's app switches on; Kind says which transport code it is.
type Reason struct {
	Kind error
	Code string
}

func (r *Reason) Error() string { return r.Code }

// Unwrap lets errors.Is find the Kind.
func (r *Reason) Unwrap() error { return r.Kind }

// The reasons a write is refused for.
var (
	// ErrVersionConflict: the head is no longer the version the operator read (or the scope already has its first version).
	ErrVersionConflict = &Reason{ErrFailedPrecondition, "VERSION_CONFLICT"}
	// ErrSchemaTooNew: a device of the scope reported a schema_max below the schema_version of the write.
	ErrSchemaTooNew = &Reason{ErrFailedPrecondition, "SCHEMA_TOO_NEW"}
	// ErrDeviceExists: the device id is taken, by a live credential or a revoked one.
	ErrDeviceExists = &Reason{ErrFailedPrecondition, "DEVICE_EXISTS"}
)

// Limits. MaxPayload is checked on the raw bytes; the column's CHECK is the looser last net.
const (
	MaxPayload = 256 << 10
	MaxComment = 500
	MaxError   = 500
)

var idFormat = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`) // the CHECK of config_heads.scope_id and config_applied.device_id

// ValidID says whether s can be a scope or a device id: neutral lowercase ids, at most 63 characters.
func ValidID(s string) bool { return idFormat.MatchString(s) }

// What a device says about the version it was given.
const (
	StatusApplied        = "applied"
	StatusRejected       = "rejected"
	StatusPendingRestart = "pending_restart"
)

// ValidStatus says whether s is one of the three statuses.
func ValidStatus(s string) bool {
	return s == StatusApplied || s == StatusRejected || s == StatusPendingRestart
}

// Config is one version of the configuration of a scope. Payload is a JSON object.
type Config struct {
	ScopeID       string
	Version       int64
	SchemaVersion int32
	Payload       []byte
	Comment       string
	CreatedBy     string
	CreatedAt     time.Time
}

// Head is the current version of a scope, without its payload.
type Head struct {
	Version       int64
	SchemaVersion int32
}

// Put is what an operator writes: the next version of a scope, on top of ExpectedVersion (0 for the first).
type Put struct {
	ScopeID         string
	ExpectedVersion int64
	SchemaVersion   int32
	Payload         []byte
	Comment         string
}

// VersionInfo is a version in the history, without its payload.
type VersionInfo struct {
	Version       int64
	SchemaVersion int32
	Comment       string
	CreatedBy     string
	CreatedAt     time.Time
}

// Applied is the latest state a device reported for a scope.
type Applied struct {
	DeviceID   string
	ScopeID    string
	Version    int64
	SchemaMax  int32
	Status     string
	Error      string
	ReportedAt time.Time
}

// DeviceCredential is what is kept of a device's token: the scope it is bound to and the SHA-256 of the token, never the token.
type DeviceCredential struct {
	ScopeID   string
	TokenHash []byte
	Revoked   bool
}

// ScopeStatus is the head against what the devices of the scope report.
type ScopeStatus struct {
	Head    Head
	Devices []Applied
}
