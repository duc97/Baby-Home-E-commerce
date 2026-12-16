package main

import (
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig/dynconfigtest"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/gateway/internal/ratelimit"
)

func defaults() tunables {
	return defaultTunables(Config{CatalogTimeout: 800 * time.Millisecond, UserTimeout: 5 * time.Second, CartTimeout: 3 * time.Second, OrderTimeout: 25 * time.Second, ContentTimeout: 800 * time.Millisecond})
}

func validate(t tunables) error { return t.validate(defaults()) }

// What an operator writes to scope svc-gateway meets the real payload type and its bounds.
func TestThePayloadOfScopeSvcGateway(t *testing.T) {
	src, err := dynconfig.New(dynconfig.Options[tunables]{Service: serviceName, Defaults: defaults(), Validate: validate})
	if err != nil {
		t.Fatal(err)
	}
	got, err := src.Parse([]byte(`{}`))
	if err != nil || got.RateLimits.Fields["search"] != ratelimit.Defaults().Fields["search"] {
		t.Fatalf("{} must be the defaults: %v %+v", err, got.RateLimits.Fields["search"])
	}
	if got.Upstreams.Order.Timeout != dynconfig.Duration(25*time.Second) || got.Upstreams.Catalog.MinCalls != 10 || got.Upstreams.Catalog.FailurePercent != 50 {
		t.Fatalf("the upstreams default to the environment's timeouts and today's breaker: %+v", got.Upstreams)
	}
	got, err = src.Parse([]byte(`{"upstreams":{"catalog":{"timeout":"1s"}}}`))
	if err != nil || got.Upstreams.Catalog.Timeout != dynconfig.Duration(time.Second) || got.Upstreams.Catalog.MinCalls != 10 || got.Upstreams.User.Timeout != dynconfig.Duration(5*time.Second) {
		t.Fatalf("an override changes its own key only: %v %+v", err, got.Upstreams)
	}
	got, err = src.Parse([]byte(`{"rateLimits":{"fields":{"search":{"every":"100ms","burst":60}}}}`))
	if err != nil || got.RateLimits.Fields["search"] != (ratelimit.Limit{Every: 100 * time.Millisecond, Burst: 60}) ||
		got.RateLimits.Fields["viewer"] != ratelimit.Defaults().Fields["viewer"] || got.RateLimits.Unknown != ratelimit.Defaults().Unknown {
		t.Fatalf("an override changes its own key only: %v %+v", err, got.RateLimits.Fields["search"])
	}
	for name, payload := range map[string]string{
		"an unknown key":             `{"rateLimit":{}}`,
		"a field the code has not":   `{"rateLimits":{"fields":{"nope":{"every":"1s","burst":5}}}}`,
		"out of bounds":              `{"rateLimits":{"fields":{"search":{"every":"1ms","burst":99999}}}}`,
		"loosening deleteAccount":    `{"rateLimits":{"fields":{"deleteAccount":{"every":"1s","burst":5}}}}`,
		"a number for a duration":    `{"rateLimits":{"fields":{"search":{"every":200,"burst":30}}}}`,
		"a timeout past envoy's":     `{"upstreams":{"order":{"timeout":"30s"}}}`,
		"a breaker that never opens": `{"upstreams":{"catalog":{"failurePercent":100}}}`,
	} {
		if _, err := src.Parse([]byte(payload)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A running gateway follows its scope over the real client: the limit changes within a poll, a refused version changes nothing.
func TestTheGatewayFollowsItsScope(t *testing.T) {
	sc := dynconfigtest.New(t)
	sc.Put(`{}`)
	src := dynconfigtest.Source(t, sc, defaults(), validate)
	sc.Put(`{"rateLimits":{"unlisted":{"every":"1s","burst":5}}}`)
	dynconfigtest.Eventually(t, "unlisted applied", func() bool { return src.Get().RateLimits.Unlisted.Burst == 5 })
	sc.Put(`{"rateLimits":{"unknown":{"every":"100ms","burst":10}}}`) // looser than the code's: refused
	time.Sleep(300 * time.Millisecond)
	if got := src.Get().RateLimits; got.Unlisted.Burst != 5 || got.Unknown != ratelimit.Defaults().Unknown {
		t.Fatalf("a refused version must change nothing: %+v", got)
	}
}
