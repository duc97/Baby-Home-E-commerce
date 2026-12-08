// Package devdb is the guard every dev-only data tool (catalogseed, userseed) runs before it
// connects: seed data must never go past this machine.
package devdb

import (
	"net/url"

	"github.com/jackc/pgx/v5"
)

// redirectingParams change where pgx connects without touching the URL's host part.
var redirectingParams = []string{"host", "hostaddr", "service", "servicefile"}

// IsLocalDSN accepts only a postgres:// URL that pgx would dial on the loopback interface. It
// judges pgx's own parse (query parameters and PG* variables can override the URL's host), and
// refuses the redirecting parameters outright. The keyword form ("host=... dbname=...") and
// unix sockets are refused rather than reasoned about: a guard should fail closed.
func IsLocalDSN(dsn string) bool {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return false
	}
	for _, p := range redirectingParams {
		if u.Query().Has(p) {
			return false
		}
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || !isLoopback(cfg.Host) {
		return false
	}
	for _, fb := range cfg.Fallbacks {
		if !isLoopback(fb.Host) {
			return false
		}
	}
	return true
}

func isLoopback(host string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}
