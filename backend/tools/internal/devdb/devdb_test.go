package devdb

import "testing"

func TestIsLocalDSN(t *testing.T) {
	for dsn, want := range map[string]bool{
		"postgres://u:p@127.0.0.1:5432/catalog":           true,
		"postgres://u:p@localhost:55001/catalog":          true,
		"postgres://u:p@[::1]:5432/catalog":               true,
		"postgres://u:p@db.internal:5432/catalog":         false,
		"postgres://u:p@10.0.0.5:5432/catalog":            false,
		"host=db.prod user=u dbname=catalog":              false, // keyword form: not parsed, refused
		"postgres://u:p@127.0.0.1.evil.example/catalog":   false,
		"postgres://u:p@localhost.evil.example:5432/data": false,
		// pgx lets query parameters override the URL's host: the guard must judge what pgx dials
		"postgres://u:p@127.0.0.1:5432/catalog?host=prod.example.com":            false,
		"postgres://u:p@localhost:5432/catalog?hostaddr=10.0.0.5":                false,
		"postgres://u:p@localhost:5432/catalog?service=prod":                     false,
		"postgres://u:p@localhost:5432/catalog?servicefile=/tmp/pg_service.conf": false,
		"postgres://u:p@127.0.0.1:5432,db.prod:5432/catalog":                     false, // a fallback host
		"postgres://u:p@localhost:5432/catalog?host=/var/run/postgresql":         false, // unix socket: refused too
		"postgres://u:p@127.0.0.1:5432/catalog?sslmode=disable":                  true,
	} {
		if got := IsLocalDSN(dsn); got != want {
			t.Errorf("IsLocalDSN(%q) = %v, want %v", dsn, got, want)
		}
	}
}
