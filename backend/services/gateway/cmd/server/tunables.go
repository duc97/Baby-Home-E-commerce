package main

import (
	"context"
	"errors"
	"log/slog"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/ratelimit"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/resilience"
)

// tunables is the payload of the config scope svc-gateway: what an operator may change without a redeploy. A key left out keeps
// the compiled default, so the first version may be "{}".
type tunables struct {
	RateLimits ratelimit.Tunables  `json:"rateLimits"`
	Upstreams  resilience.Tunables `json:"upstreams"`
}

// defaultTunables are what the gateway runs on until a config is applied: the code's limits and the environment's timeouts.
func defaultTunables(cfg Config) tunables {
	return tunables{RateLimits: ratelimit.Defaults(), Upstreams: resilience.Tunables{
		Catalog: resilience.Default(cfg.CatalogTimeout), User: resilience.Default(cfg.UserTimeout), Cart: resilience.Default(cfg.CartTimeout),
		Order: resilience.Default(cfg.OrderTimeout), Content: resilience.Default(cfg.ContentTimeout),
	}}
}

func (t tunables) validate(def tunables) error {
	return errors.Join(t.RateLimits.Validate(), t.Upstreams.Validate(def.Upstreams))
}

func newTunables(ctx context.Context, logger *slog.Logger, cfg Config) (*dynconfig.Source[tunables], error) {
	def := defaultTunables(cfg)
	src, err := dynconfig.New(dynconfig.Options[tunables]{
		Service: serviceName, URL: cfg.ConfigDeviceURL, TokenFile: cfg.ConfigToken, DeviceID: cfg.ConfigDeviceID,
		Defaults: def, Validate: func(t tunables) error { return t.validate(def) }, Logger: logger,
	})
	if err != nil {
		return nil, err
	}
	return src, src.Start(ctx)
}
