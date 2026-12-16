package dynconfig_test

import (
	"errors"
	"testing"
	"time"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/dynconfig/dynconfigtest"
)

type tun struct {
	TTL   dynconfig.Duration `json:"ttl"`
	Burst int                `json:"burst"`
}

func defaults() tun { return tun{TTL: dynconfig.Duration(5 * time.Minute), Burst: 10} }

func validate(t tun) error {
	if t.Burst < 1 || t.Burst > 100 {
		return errors.New("burst out of bounds")
	}
	return nil
}

// A service starts before its scope exists (it runs on its defaults and keeps trying), applies the first version when
// it is written, follows the next one, and refuses a bad one without losing the good one: all without a restart.
func TestASourceFollowsItsScopeAndNeverLeavesTheLastGoodConfig(t *testing.T) {
	sc := dynconfigtest.New(t)
	s := dynconfigtest.Source(t, sc, defaults(), validate)
	if s.Get().Burst != 10 {
		t.Fatal("before any config: the defaults")
	}
	if s.Version() != 0 {
		t.Fatal("before any config: version 0")
	}
	dynconfigtest.Eventually(t, "the service asks for its scope", func() bool { return sc.Hits() > 0 })
	if s.Get().Burst != 10 {
		t.Fatal("a scope nobody wrote yet: still the defaults")
	}
	sc.Put(`{"burst": 20}`)
	dynconfigtest.Eventually(t, "v1 applied", func() bool { return s.Get().Burst == 20 })
	sc.Put(`{"burst": 30, "ttl": "1m"}`)
	dynconfigtest.Eventually(t, "v2 applied", func() bool { return s.Get().Burst == 30 && s.Get().TTL == dynconfig.Duration(time.Minute) })
	if s.Version() != 2 {
		t.Fatalf("config_version %d, want 2", s.Version())
	}
	sc.Put(`{"burst": 5000}`)
	time.Sleep(300 * time.Millisecond) // several polls: v3 is out of bounds
	if got := s.Get(); got.Burst != 30 {
		t.Fatalf("a rejected version replaced the last good one: %+v", got)
	}
	if s.Version() != 2 {
		t.Fatalf("a rejected version moved config_version to %d", s.Version())
	}
}

// BenchmarkGetApplied is Get once a config has been applied: the path every request of a service takes.
func BenchmarkGetApplied(b *testing.B) {
	sc := dynconfigtest.New(b)
	sc.Put(`{"burst": 20}`)
	s := dynconfigtest.Source(b, sc, defaults(), validate)
	dynconfigtest.Eventually(b, "applied", func() bool { return s.Get().Burst == 20 })
	b.ReportAllocs()
	for b.Loop() {
		_ = s.Get()
	}
}
