package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// seed writes the whole dataset in one transaction. Rows are keyed by fixed ids, so a second
// run with the same data inserts nothing. ON CONFLICT names the primary key only: any other
// violation (a duplicate phone, a second default address) must fail loudly, not vanish.
func seed(ctx context.Context, conn *pgx.Conn, ds dataset) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	b := &pgx.Batch{}
	for _, d := range ds.Divisions { // provinces come first: wards reference them
		b.Queue(`INSERT INTO admin_divisions (code, name, level, parent_code, effective_from)
			VALUES ($1, $2, $3, NULLIF($4, ''), '2025-07-01') ON CONFLICT (code) DO NOTHING`,
			d.Code, d.Name, d.Level, d.Parent)
	}
	for _, u := range ds.Users {
		b.Queue(`INSERT INTO users (id, phone_e164, email, full_name, date_of_birth, province_code, parenting_stage,
			                       status, deleted_at, created_at, updated_at)
			VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), NULLIF($4, ''), $5, NULLIF($6, ''), NULLIF($7, ''), $8, $9, $10, $10)
			ON CONFLICT (id) DO NOTHING`,
			u.ID, u.Phone, u.Email, u.FullName, nullDate(u.DOB), u.Province, u.Stage, u.Status, u.DeletedAt, u.CreatedAt)
	}
	for _, r := range ds.Roles {
		b.Queue(`INSERT INTO user_roles (user_id, role, granted_by) VALUES ($1, $2, $3) ON CONFLICT (user_id, role) DO NOTHING`,
			r.UserID, r.Role, r.GrantedBy)
	}
	for _, c := range ds.Children {
		b.Queue(`INSERT INTO children (id, user_id, nickname, birth_month, gender)
			VALUES ($1, $2, $3, $4, NULLIF($5, '')) ON CONFLICT (id) DO NOTHING`,
			c.ID, c.UserID, c.Nickname, c.BirthMonth, c.Gender)
	}
	for _, a := range ds.Addresses {
		b.Queue(`INSERT INTO addresses (id, user_id, label, recipient_name, phone_e164, province_code, ward_code, street_line,
			                          is_default, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10) ON CONFLICT (id) DO NOTHING`,
			a.ID, a.UserID, a.Label, a.Recipient, a.Phone, a.Province, a.Ward, a.Street, a.Default, a.CreatedAt)
	}
	for _, c := range ds.Consents {
		b.Queue(`INSERT INTO user_consents (id, user_id, purpose, granted, policy_version, source, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (id) DO NOTHING`,
			c.ID, c.UserID, c.Purpose, c.Granted, c.Policy, c.Source, c.At)
	}
	for _, p := range ds.Prefs {
		b.Queue(`INSERT INTO notification_preferences (user_id, topic, enabled) VALUES ($1, $2, $3)
			ON CONFLICT (user_id, topic) DO NOTHING`, p.UserID, p.Topic, p.Enabled)
	}

	results := tx.SendBatch(ctx, b)
	for i := 0; i < b.Len(); i++ {
		if _, err := results.Exec(); err != nil {
			_ = results.Close()
			return fmt.Errorf("statement %d of %d: %w", i+1, b.Len(), err)
		}
	}
	if err := results.Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// nullDate is NULL for a zero date.
func nullDate(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}
