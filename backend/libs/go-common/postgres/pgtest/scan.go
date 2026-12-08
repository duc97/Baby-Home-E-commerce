package pgtest

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Querier is what the scan needs of a connection or a pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Leftovers returns every table.column of the public schema that holds needle: uuid columns by
// equality (when needle is a uuid), bytea by byte search, everything else (text, varchar, citext,
// jsonb, arrays, numbers, dates) by its text form. A text needle such as a phone skips the uuid columns.
func Leftovers(ctx context.Context, db Querier, needle string) ([]string, error) {
	rows, err := db.Query(ctx, `
	  SELECT c.table_name, c.column_name, c.data_type
	  FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
	  WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE' ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	type col struct{ table, name, typ string }
	var cols []col
	for rows.Next() {
		var c col
		if err := rows.Scan(&c.table, &c.name, &c.typ); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_, notUUID := uuid.Parse(needle) // an error unless needle is a uuid
	var hits []string
	for _, c := range cols {
		tbl, name := pgx.Identifier{c.table}.Sanitize(), pgx.Identifier{c.name}.Sanitize()
		var q string
		switch {
		case c.typ == "uuid" && notUUID != nil:
			continue
		case c.typ == "uuid":
			q = fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE %s = $1::uuid)`, tbl, name)
		case c.typ == "bytea":
			q = fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE position(convert_to($1::text, 'UTF8') in %s) > 0)`, tbl, name)
		default:
			q = fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE %s::text LIKE '%%' || $1::text || '%%')`, tbl, name)
		}
		var found bool
		if err := db.QueryRow(ctx, q, needle).Scan(&found); err != nil {
			return nil, fmt.Errorf("scan %s.%s: %w", c.table, c.name, err)
		}
		if found {
			hits = append(hits, c.table+"."+c.name)
		}
	}
	return hits, nil
}
