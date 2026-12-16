// Package migrations embeds the notification service's goose migrations, so cmd/migrate carries them
// inside its binary (docs/backend-plan.html §4.3: run once before each deploy, never at startup).
package migrations

import "embed"

// FS holds every migration file.
//
//go:embed *.sql
var FS embed.FS
