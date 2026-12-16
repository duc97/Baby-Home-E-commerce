package telemetry

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestCountAddsOnePerCallPerLabelSet(t *testing.T) {
	rd := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(rd)))
	ctx := context.Background()
	Count(ctx, "test_total", "result", "ok")
	Count(ctx, "test_total", "result", "ok")
	Count(ctx, "test_total", "result", "fail")
	var got metricdata.ResourceMetrics
	if err := rd.Collect(ctx, &got); err != nil {
		t.Fatal(err)
	}
	sum := map[string]int64{}
	for _, sm := range got.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == "test_total" {
				for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
					v, _ := dp.Attributes.Value("result")
					sum[v.AsString()] = dp.Value
				}
			}
		}
	}
	if sum["ok"] != 2 || sum["fail"] != 1 {
		t.Errorf("counts %v, want ok 2 fail 1", sum)
	}
}

func TestGaugeReportsTheCurrentValueAtEachCollection(t *testing.T) {
	rd := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(rd)))
	v := int64(3)
	Gauge("test_gauge", func() int64 { return v }, "scope", "svc-x")
	for _, want := range []int64{3, 7} {
		v = want
		var got metricdata.ResourceMetrics
		if err := rd.Collect(context.Background(), &got); err != nil {
			t.Fatal(err)
		}
		var have int64 = -1
		for _, sm := range got.ScopeMetrics {
			for _, m := range sm.Metrics {
				if m.Name == "test_gauge" {
					dp := m.Data.(metricdata.Gauge[int64]).DataPoints[0]
					if s, _ := dp.Attributes.Value("scope"); s.AsString() != "svc-x" {
						t.Errorf("scope label %q", s.AsString())
					}
					have = dp.Value
				}
			}
		}
		if have != want {
			t.Errorf("gauge %d, want %d", have, want)
		}
	}
}
