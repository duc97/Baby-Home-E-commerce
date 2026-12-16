// Package repository is config's database access: sqlc queries behind the interfaces the service declares.
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/audit"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/outbox"
	configchangedv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/events/config/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/model"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/config/internal/repository/sqlcdb"
)

// scopeNamespace turns a scope id (text) into the uuid the shared outbox table wants as aggregate_id: UUIDv5, so the
// same scope always has the same aggregate id.
var scopeNamespace = uuid.MustParse("6f1c2c52-6d0e-4a6a-9b40-3c1d5f0a7e21")

// Config is the database of config: the staff and the device side.
type Config struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// New uses the pool.
func New(pool *pgxpool.Pool) *Config { return &Config{pool: pool, q: sqlcdb.New(pool)} }

// writeError maps what Postgres refuses to the caller's reasons.
func writeError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && (pe.Code == "23503" || pe.Code == "23514") { // a version the scope never had, a CHECK
		return fmt.Errorf("%w: %s", model.ErrInvalidArgument, pe.ConstraintName)
	}
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrNotFound
	}
	return err
}

// Put writes the next version of a scope in ONE transaction: the head moves, the version row, the config.changed event
// and the audit row commit together or not at all. The head moves first, by UPDATE ... WHERE version = expected: the row
// lock makes a second writer wait, then find the head changed and match nothing, so the loser gets VERSION_CONFLICT and
// never a primary-key error. The first write of a scope (expected 0) is an INSERT ... ON CONFLICT DO NOTHING, which a
// concurrent first writer also loses.
func (r *Config) Put(ctx context.Context, actor uuid.UUID, p model.Put) (int64, error) {
	var version int64
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		// A device that cannot read the new schema would reject it: refuse here, where the operator can see why.
		if lowest, err := q.MinSchemaMax(ctx, p.ScopeID); err != nil {
			return err
		} else if lowest > 0 && p.SchemaVersion > lowest {
			return model.ErrSchemaTooNew
		}
		var err error
		if p.ExpectedVersion == 0 {
			version, err = q.CreateHead(ctx, p.ScopeID)
		} else {
			version, err = q.AdvanceHead(ctx, sqlcdb.AdvanceHeadParams{ScopeID: p.ScopeID, Version: p.ExpectedVersion})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrVersionConflict
		}
		if err != nil {
			return err
		}
		if err := q.InsertVersion(ctx, sqlcdb.InsertVersionParams{ScopeID: p.ScopeID, Version: version, SchemaVersion: p.SchemaVersion,
			Payload: p.Payload, Comment: p.Comment, CreatedBy: actor.String()}); err != nil {
			return err
		}
		eventID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := outbox.Append(ctx, tx, "config_scope", uuid.NewSHA1(scopeNamespace, []byte(p.ScopeID)).String(), "config.changed",
			&configchangedv1.ConfigChanged{EventId: eventID.String(), OccurredAt: timestamppb.Now(), ScopeId: p.ScopeID, Version: version, SchemaVersion: p.SchemaVersion}); err != nil {
			return err
		}
		// The payload stays out of the audit row: the version row is the record, and a payload may name a site.
		before, _ := json.Marshal(map[string]any{"version": p.ExpectedVersion})
		after, _ := json.Marshal(map[string]any{"version": version, "schema_version": p.SchemaVersion})
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "config.put", EntityType: "config_scope", EntityID: p.ScopeID, Before: before, After: after})
	})
	if err != nil {
		return 0, writeError(err)
	}
	return version, nil
}

// Get returns one version of a scope; version 0 is the current one.
func (r *Config) Get(ctx context.Context, scopeID string, version int64) (model.Config, error) {
	var v sqlcdb.ConfigVersion
	var err error
	if version == 0 {
		v, err = r.q.GetHeadVersion(ctx, scopeID)
	} else {
		v, err = r.q.GetVersion(ctx, sqlcdb.GetVersionParams{ScopeID: scopeID, Version: version})
	}
	if err != nil {
		return model.Config{}, notFound(err)
	}
	return model.Config{ScopeID: v.ScopeID, Version: v.Version, SchemaVersion: v.SchemaVersion, Payload: v.Payload, Comment: v.Comment, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt}, nil
}

// Head returns the current version of a scope and its schema version.
func (r *Config) Head(ctx context.Context, scopeID string) (model.Head, error) {
	h, err := r.q.GetHead(ctx, scopeID)
	if err != nil {
		return model.Head{}, notFound(err)
	}
	return model.Head{Version: h.Version, SchemaVersion: h.SchemaVersion}, nil
}

// ListVersions returns up to limit versions below before, newest first.
func (r *Config) ListVersions(ctx context.Context, scopeID string, before int64, limit int32) ([]model.VersionInfo, error) {
	rows, err := r.q.ListVersions(ctx, sqlcdb.ListVersionsParams{ScopeID: scopeID, Version: before, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]model.VersionInfo, 0, len(rows))
	for _, v := range rows {
		out = append(out, model.VersionInfo{Version: v.Version, SchemaVersion: v.SchemaVersion, Comment: v.Comment, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt})
	}
	return out, nil
}

// ScopeStatus returns the head of a scope and the latest report of each of its devices (at most 1000, by id).
func (r *Config) ScopeStatus(ctx context.Context, scopeID string) (model.ScopeStatus, error) {
	head, err := r.Head(ctx, scopeID)
	if err != nil {
		return model.ScopeStatus{}, err
	}
	rows, err := r.q.ListApplied(ctx, scopeID)
	if err != nil {
		return model.ScopeStatus{}, err
	}
	st := model.ScopeStatus{Head: head, Devices: make([]model.Applied, 0, len(rows))}
	for _, a := range rows {
		st.Devices = append(st.Devices, model.Applied{DeviceID: a.DeviceID, ScopeID: scopeID, Version: a.Version, SchemaMax: a.SchemaMax, Status: a.Status, Error: a.Error, ReportedAt: a.ReportedAt})
	}
	return st, nil
}

// ReportApplied upserts the latest state of a device for a scope: a report is never queued, the last one wins.
func (r *Config) ReportApplied(ctx context.Context, a model.Applied) error {
	return writeError(r.q.UpsertApplied(ctx, sqlcdb.UpsertAppliedParams{DeviceID: a.DeviceID, ScopeID: a.ScopeID, Version: a.Version,
		SchemaMax: a.SchemaMax, Status: a.Status, Error: a.Error}))
}

// RegisterDevice stores the hash of a new device's token and the audit row in one transaction. The id may not exist yet.
func (r *Config) RegisterDevice(ctx context.Context, actor uuid.UUID, scopeID, deviceID string, tokenHash []byte) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		n, err := r.q.WithTx(tx).InsertDevice(ctx, sqlcdb.InsertDeviceParams{DeviceID: deviceID, ScopeID: scopeID, TokenHash: tokenHash})
		if err != nil {
			return writeError(err)
		}
		if n == 0 {
			return model.ErrDeviceExists
		}
		after, _ := json.Marshal(map[string]any{"scope_id": scopeID}) // never the token or its hash
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "config.device_register", EntityType: "config_device", EntityID: deviceID, After: after})
	})
}

// RevokeDevice sets revoked_at and writes the audit row in one transaction.
func (r *Config) RevokeDevice(ctx context.Context, actor uuid.UUID, deviceID string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		scopeID, err := r.q.WithTx(tx).RevokeDevice(ctx, deviceID)
		if err != nil {
			return notFound(err)
		}
		before, _ := json.Marshal(map[string]any{"scope_id": scopeID})
		return audit.Append(ctx, tx, audit.Entry{Actor: actor, Action: "config.device_revoke", EntityType: "config_device", EntityID: deviceID, Before: before})
	})
}

// Credential returns what is kept of a device's token.
func (r *Config) Credential(ctx context.Context, deviceID string) (model.DeviceCredential, error) {
	c, err := r.q.GetDeviceCredential(ctx, deviceID)
	if err != nil {
		return model.DeviceCredential{}, notFound(err)
	}
	return model.DeviceCredential{ScopeID: c.ScopeID, TokenHash: c.TokenHash, Revoked: c.Revoked}, nil
}
