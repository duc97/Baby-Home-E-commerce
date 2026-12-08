package telemetry_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
)

// attrs returns the attribute sets of every data point of every metric whose name contains "duration".
func attrs(t *testing.T, rd *sdkmetric.ManualReader) []attribute.Set {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := rd.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var out []attribute.Set
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if h, ok := m.Data.(metricdata.Histogram[float64]); ok && (m.Name == "http.server.request.duration" || m.Name == "http.server.duration") {
				for _, dp := range h.DataPoints {
					out = append(out, dp.Attributes)
				}
			}
		}
	}
	return out
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// tracing records every span into the returned recorder and propagates W3C trace context.
func tracing(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	return rec
}

const sentTrace, sentSpan = "0af7651916cd43dd8448eb211c80319c", "b7ad6b7169203331"

func TestAPublicListenerIgnoresAnIncomingTraceAndNoSpanCarriesTheShoppersAddress(t *testing.T) {
	rec := tracing(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", func(http.ResponseWriter, *http.Request) {})
	for _, public := range []bool{true, false} {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("traceparent", "00-"+sentTrace+"-"+sentSpan+"-01")
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		telemetry.HTTP("svc", public, logging.Middleware(quiet)(mux)).ServeHTTP(httptest.NewRecorder(), req)
	}
	spans := rec.Ended()
	if len(spans) != 2 {
		t.Fatalf("want 2 spans, got %d", len(spans))
	}
	if spans[0].SpanContext().TraceID().String() == sentTrace || spans[0].Parent().IsValid() {
		t.Errorf("a public listener joined the client's trace: %v", spans[0].Parent())
	}
	if spans[1].SpanContext().TraceID().String() != sentTrace || spans[1].Parent().SpanID().String() != sentSpan {
		t.Errorf("an internal listener must continue the caller's trace: %v", spans[1].Parent())
	}
	for _, sp := range spans {
		for _, a := range sp.Attributes() {
			if a.Value.String() == "203.0.113.9" {
				t.Errorf("%s carries the forwarded address", a.Key)
			}
		}
	}
}

func TestACallInsideATraceIsOneTraceAndACallOutsideStartsNone(t *testing.T) {
	rec := tracing(t)
	innerMux := http.NewServeMux()
	innerMux.HandleFunc("POST /svc.v1.S/Do", func(http.ResponseWriter, *http.Request) {})
	inner := httptest.NewServer(telemetry.HTTP("inner", false, logging.Middleware(quiet)(innerMux)))
	defer inner.Close()
	client := &http.Client{Transport: telemetry.Client(http.DefaultTransport)}
	call := func(ctx context.Context) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, inner.URL+"/svc.v1.S/Do", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}

	call(context.Background()) // a job's call: no parent, so no client span; the callee still records its own root
	if n := len(rec.Ended()); n != 1 {
		t.Fatalf("a call outside a trace made %d spans, want only the callee's", n)
	}
	outerMux := http.NewServeMux()
	outerMux.HandleFunc("GET /y", func(_ http.ResponseWriter, r *http.Request) { call(r.Context()) })
	telemetry.HTTP("outer", true, logging.Middleware(quiet)(outerMux)).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/y", nil))

	spans := rec.Ended()[1:] // inner server, client, outer server, in the order they ended
	if len(spans) != 3 {
		t.Fatalf("want 3 spans, got %d", len(spans))
	}
	srvIn, cli, srvOut := spans[0], spans[1], spans[2]
	if cli.Name() != "/svc.v1.S/Do" || cli.Parent().SpanID() != srvOut.SpanContext().SpanID() || srvIn.Parent().SpanID() != cli.SpanContext().SpanID() ||
		srvIn.SpanContext().TraceID() != srvOut.SpanContext().TraceID() {
		t.Errorf("not one trace: server %v, client %q %v, inner %v", srvOut.Name(), cli.Name(), cli.Parent(), srvIn.Parent())
	}
}

func TestHTTPRecordsRouteGRPCStatusAndNoHost(t *testing.T) {
	rd := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(rd)))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /svc.v1.S/Fail", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set(http.TrailerPrefix+"Grpc-Status", "13") // a gRPC error: HTTP 200 + trailer
	})
	rec := tracing(t)
	h := telemetry.HTTP("svc", false, logging.Middleware(quiet)(mux))

	req := httptest.NewRequest(http.MethodPost, "http://attacker-chosen-host.example/svc.v1.S/Fail", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)

	sets := attrs(t, rd)
	if len(sets) != 1 {
		t.Fatalf("want one series, got %d", len(sets))
	}
	s := sets[0]
	if v, _ := s.Value("http.route"); v.AsString() != "/svc.v1.S/Fail" {
		t.Errorf("http.route = %q", v.AsString())
	}
	if v, ok := s.Value("rpc.grpc.status_code"); !ok || v.AsInt64() != 13 {
		t.Errorf("rpc.grpc.status_code = %v, %v", v, ok)
	}
	if sp := rec.Ended(); len(sp) != 1 || sp[0].Status().Code != codes.Error || sp[0].Name() != "POST /svc.v1.S/Fail" {
		t.Errorf("a gRPC error must mark the span failed, named by its route: %v", sp)
	}
	for _, k := range []string{"server.address", "net.host.name"} {
		if v, ok := s.Value(attribute.Key(k)); ok && v.AsString() != "svc" {
			t.Errorf("%s = %q: the client's Host leaked into the series", k, v.AsString())
		}
	}
}

func TestStartWithoutEndpointSendsNothing(t *testing.T) {
	shutdown, err := telemetry.Start(context.Background(), quiet, "svc", "dev", "", "", 0)
	if err != nil || shutdown(context.Background()) != nil {
		t.Fatalf("Start/shutdown: %v", err)
	}
}

func TestADeadBackendDoesNotSlowRequestsAndShutdownGivesUp(t *testing.T) {
	shutdown, err := telemetry.Start(context.Background(), quiet, "svc", "dev", "http://127.0.0.1:1", "http://127.0.0.1:1", 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", func(http.ResponseWriter, *http.Request) {})
	h := telemetry.HTTP("svc", true, logging.Middleware(quiet)(mux))
	start := time.Now()
	for range 200 {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("200 requests took %s with the backend down", d)
	}
	start = time.Now()
	_ = shutdown(context.Background())
	if d := time.Since(start); d > 6*time.Second {
		t.Errorf("shutdown took %s, want at most about 5 s", d)
	}
}
