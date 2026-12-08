// Package kafkatest starts a throwaway single-node Kafka (KRaft). For tests only. It is Confluent's image, because
// testcontainers' Kafka module knows only that one; the dev stack runs Apache's (infra/docker-compose.yml): the same broker code.
package kafkatest

import (
	"context"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	tckafka "github.com/testcontainers/testcontainers-go/modules/kafka"
)

// Start returns the broker addresses of a fresh server.
func Start(t testing.TB) []string {
	t.Helper()
	if t, ok := t.(*testing.T); ok {
		testcontainers.SkipIfProviderIsNotHealthy(t)
	}
	ctx := context.Background()
	c, err := tckafka.Run(ctx, "confluentinc/confluent-local:7.5.0", tckafka.WithClusterID("kraftCluster"))
	if c != nil {
		t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	}
	if err != nil {
		t.Fatal(err)
	}
	brokers, err := c.Brokers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return brokers
}
