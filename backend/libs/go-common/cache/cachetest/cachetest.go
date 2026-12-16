// Package cachetest starts throwaway cache servers for tests: every test of code that runs on
// the cache runs once per server, so "Redis or Dragonfly" stays true (docs/backend-plan.html §4.4).
package cachetest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

// Servers are the images a cache test runs against, by name.
var Servers = map[string]testcontainers.ContainerRequest{
	"redis": {Image: "redis:7-alpine"}, // infra/docker-compose.yml's default
	"dragonfly": {
		Image: "docker.dragonflydb.io/dragonflydb/dragonfly:v1.40.0", // keep in step with infra/docker-compose.dragonfly.yml
		Cmd:   []string{"--proactor_threads=2"},                      // its memory floor grows with threads
	},
}

// Run calls test once per server, each with a fresh one.
func Run(t *testing.T, test func(t *testing.T, url config.SecretFile)) {
	for name, req := range Servers {
		t.Run(name, func(t *testing.T) { test(t, Start(t, req)) })
	}
}

// Start runs the server and returns its URL as a credential file, the way a service gets it.
func Start(t testing.TB, req testcontainers.ContainerRequest) config.SecretFile {
	t.Helper()
	if t, ok := t.(*testing.T); ok { // benchmarks run it too
		testcontainers.SkipIfProviderIsNotHealthy(t)
	}
	ctx := context.Background()
	req.ExposedPorts = []string{"6379/tcp"}
	req.WaitingFor = wait.ForListeningPort("6379/tcp")
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: req, Started: true})
	if c != nil {
		t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	}
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := c.PortEndpoint(ctx, "6379/tcp", "redis")
	if err != nil {
		t.Fatal(err)
	}
	return File(t, endpoint)
}

// File writes url to a file and returns it as a config.SecretFile.
func File(t testing.TB, url string) config.SecretFile {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cache_url")
	if err := os.WriteFile(path, []byte(url+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var f config.SecretFile
	if err := f.UnmarshalText([]byte(path)); err != nil {
		t.Fatal(err)
	}
	return f
}
