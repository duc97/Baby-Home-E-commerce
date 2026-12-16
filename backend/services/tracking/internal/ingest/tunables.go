package ingest

import (
	"errors"
	"fmt"
)

// Tunables is what an operator may change at runtime through the config service (scope svc-tracking): how hard the intake sheds
// analytics when Kafka falls behind, and how many events one anonymous_id may send per window.
type Tunables struct {
	// Past HighWaterPercent of the buffer, product_impression is thinned to one event in SampleOneIn.
	SampleOneIn      int `json:"sampleOneIn"`
	HighWaterPercent int `json:"highWaterPercent"`
	// RatePerWindow is how many events one anonymous_id may send in 10 seconds (a page of 24 products shows 24 impressions).
	RatePerWindow int `json:"ratePerWindow"`
}

// DefaultTunables are today's values; ratePerWindow is the service's BEHAVIOR_RATE.
func DefaultTunables(ratePerWindow int) Tunables {
	return Tunables{SampleOneIn: SampleOneIn, HighWaterPercent: 50, RatePerWindow: ratePerWindow}
}

// Validate is the bounds. A rate of 1 to 100000 per window and a thinning of 1 (keep every event, on purpose) to 1000; the
// buffer's high-water mark is at most 90% so that load shedding cannot be switched off.
func (t Tunables) Validate() error {
	in := func(name string, v, lo, hi int) error {
		if v < lo || v > hi {
			return fmt.Errorf("%s must be %d to %d", name, lo, hi)
		}
		return nil
	}
	return errors.Join(in("sampleOneIn", t.SampleOneIn, 1, 1000), in("highWaterPercent", t.HighWaterPercent, 1, 90), in("ratePerWindow", t.RatePerWindow, 1, 100_000))
}
