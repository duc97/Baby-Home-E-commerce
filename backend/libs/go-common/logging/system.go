package logging

import (
	"context"
	"log/slog"
	"runtime"
	"time"
)

// Startup logs one line describing what is starting: Go version and the effective config.
// Pass the config struct loaded by config.Load — config.Secret fields print [REDACTED],
// config.SecretFile fields print their path. "Running with the wrong config" is the
// hardest class of bug to see from the outside; this line makes it visible.
func Startup(ctx context.Context, logger *slog.Logger, cfg any) {
	l := Component(logger, "startup")
	if !l.Enabled(ctx, slog.LevelInfo) {
		return
	}
	// A wrapper must pass its caller's PC, or source would point at this file.
	var pcs [1]uintptr
	runtime.Callers(2, pcs[:]) // skip runtime.Callers and Startup
	r := slog.NewRecord(time.Now(), slog.LevelInfo, "service starting", pcs[0])
	r.AddAttrs(slog.String("go_version", runtime.Version()), slog.Any("config", cfg))
	_ = l.Handler().Handle(ctx, r) // slog's own methods drop handler errors the same way
}
