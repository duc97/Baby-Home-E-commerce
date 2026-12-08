package telemetry_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/logging"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/telemetry"
)

// The same receiver as infra/observability/tempo.yml, minus what a throwaway container does not need.
const tempoConfig = `server: {http_listen_port: 3200}
distributor: {receivers: {otlp: {protocols: {http: {endpoint: "0.0.0.0:4318"}}}}}
storage: {trace: {backend: local, wal: {path: /var/tempo/wal}, local: {path: /var/tempo/blocks}}}
usage_report: {reporting_enabled: false}
`

func TestASpanPushedByStartIsReadableInTempo(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{Started: true, ContainerRequest: testcontainers.ContainerRequest{
		Image: "grafana/tempo:2.9.0", Cmd: []string{"-config.file=/etc/tempo.yml"}, ExposedPorts: []string{"4318/tcp", "3200/tcp"},
		Files:      []testcontainers.ContainerFile{{Reader: strings.NewReader(tempoConfig), ContainerFilePath: "/etc/tempo.yml", FileMode: 0o644}},
		WaitingFor: wait.ForHTTP("/ready").WithPort("3200/tcp").WithStartupTimeout(90 * time.Second),
	}})
	if c != nil {
		t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	}
	if err != nil {
		t.Fatal(err)
	}
	host, _ := c.Host(ctx)
	push, _ := c.MappedPort(ctx, "4318/tcp")
	query, _ := c.MappedPort(ctx, "3200/tcp")

	stop, err := telemetry.Start(ctx, quiet, "e2e", "dev", "", "http://"+host+":"+push.Port(), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	var id string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /hello", func(_ http.ResponseWriter, r *http.Request) {
		id = trace.SpanContextFromContext(r.Context()).TraceID().String()
	})
	telemetry.HTTP("e2e", true, logging.Middleware(quiet)(mux)).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/hello", nil))
	if err := stop(ctx); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		resp, err := http.Get("http://" + host + ":" + query.Port() + "/api/traces/" + id)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK && strings.Contains(string(body), "GET /hello") {
			return
		}
	}
	t.Fatalf("trace %s never appeared in Tempo", id)
}
