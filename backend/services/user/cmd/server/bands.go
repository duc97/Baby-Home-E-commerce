package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/repository"
)

// runBandJob repeats the children's age bands of the users whose child just moved into a new one, now and then daily until ctx ends.
// Every instance runs it: a repeat only rewrites the same record. A failure is logged and tried again at the next tick; the 7 day
// window of the query covers a few missed ones.
func runBandJob(ctx context.Context, p *repository.Profile, log *slog.Logger) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		if n, err := p.RepublishBands(ctx, time.Now()); err != nil {
			log.WarnContext(ctx, "age band republish failed", "error", err)
		} else if n > 0 {
			log.InfoContext(ctx, "republished profiles for new age bands", "users", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
