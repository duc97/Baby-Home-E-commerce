// Package telemetry pushes RED metrics and sampled traces (docs/backend-plan.html §8) over OTLP.
package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
)

// Start makes the global providers push over OTLP/HTTP: metrics to metrics (e.g. http://victoriametrics:8428) every 15 s, spans to
// traces (e.g. http://tempo:4318). An empty endpoint sends nothing, so a service run by hand needs no stack. ratio is the share of
// traces this service starts itself (only the gateway starts any, 0 elsewhere); a request that arrives with a sampled parent is
// always recorded. Call the result at shutdown; it gives up after 5 s so a dead backend cannot hold the process past its stop grace
// period, and the two providers flush in parallel so one cannot use up the other's time.
func Start(ctx context.Context, logger *slog.Logger, service, version, metrics, traces string, ratio float64) (shutdown func(context.Context) error, err error) {
	// Never Baggage: nothing a client sends should ride along. Set even without a backend, the outbox and consumers use it.
	otel.SetTextMapPropagator(propagation.TraceContext{})
	var last atomic.Int64 // an export that fails keeps failing every batch: one line a minute, in the service's own log format
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		if now := time.Now().Unix(); now-last.Load() >= 60 && last.CompareAndSwap(last.Load(), now) {
			logging.Component(logger, "telemetry").Warn("telemetry export failed", "error", err)
		}
	}))
	// OTEL_RESOURCE_ATTRIBUTES (OTel's own variable) adds deployment.environment.name: staging and prod share the k8s backends.
	res, err := resource.Merge(resource.Environment(), resource.NewSchemaless(semconv.ServiceName(service), semconv.ServiceVersion(version)))
	if err != nil {
		return nil, err
	}
	var stops []func(context.Context) error
	if metrics != "" {
		exp, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(strings.TrimRight(metrics, "/")+"/opentelemetry/v1/metrics"))
		if err != nil {
			return nil, err
		}
		mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exp, sdkmetric.WithInterval(15*time.Second))), sdkmetric.WithResource(res))
		otel.SetMeterProvider(mp)
		stops = append(stops, mp.Shutdown)
	}
	if traces != "" {
		exp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(strings.TrimRight(traces, "/")+"/v1/traces"))
		if err != nil {
			return nil, err
		}
		tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res),
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))))
		otel.SetTracerProvider(tp)
		stops = append(stops, tp.Shutdown)
	}
	return func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		errs := make([]error, len(stops))
		var wg sync.WaitGroup
		for i, stop := range stops {
			wg.Go(func() { errs[i] = stop(ctx) })
		}
		wg.Wait()
		return errors.Join(errs...)
	}, nil
}

// Client wraps a transport so each call is a child span named by its path (the RPC), and only when the caller is already inside a
// trace: a job's calls would otherwise each start a trace of their own. It adds no client metric series.
func Client(base http.RoundTripper) http.RoundTripper {
	return otelhttp.NewTransport(base, otelhttp.WithMeterProvider(noop.NewMeterProvider()),
		otelhttp.WithFilter(func(r *http.Request) bool { return trace.SpanContextFromContext(r.Context()).IsValid() }),
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return r.URL.Path }))
}

// HTTP traces and measures h (count, size, duration, one SERVER span per request). Wrap the outermost handler, around
// logging.Middleware, so the access log carries the trace id: that middleware copies the mux's Pattern back onto the request, which
// otelhttp reads to name the span and the http.route label. It never sees the client's Host header (WithServerName), so the series
// count stays bounded. public is for a listener that faces the Internet: an incoming traceparent is ignored there, so a stranger
// cannot join our traces or force sampling. gRPC answers errors with HTTP 200 and a grpc-status, so that status becomes the
// rpc.grpc.status_code attribute and marks the span as failed.
func HTTP(service string, public bool, h http.Handler) http.Handler {
	opts := []otelhttp.Option{otelhttp.WithServerName(service)}
	if public {
		opts = append(opts, otelhttp.WithPropagators(propagation.NewCompositeTextMapPropagator()))
	}
	traced := otelhttp.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if l, ok := otelhttp.LabelerFromContext(r.Context()); ok {
			// Trailers (declared or via the prefix) or, for an error before any body, a plain header.
			st := w.Header().Get("Grpc-Status")
			if st == "" {
				st = w.Header().Get(http.TrailerPrefix + "Grpc-Status")
			}
			if n, err := strconv.Atoi(st); err == nil {
				l.Add(attribute.Int("rpc.grpc.status_code", n))
				if n != 0 {
					trace.SpanFromContext(r.Context()).SetStatus(codes.Error, "grpc status "+st)
				}
			}
		}
	}), service, opts...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del("X-Forwarded-For") // otelhttp would record it as client.address: the shopper's IP, which spans must not carry
		traced.ServeHTTP(w, r)
	})
}
