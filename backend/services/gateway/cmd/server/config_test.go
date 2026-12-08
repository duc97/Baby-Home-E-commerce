package main

import (
	"strings"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/config"
)

func TestEnvExampleListsEveryVariable(t *testing.T) {
	out, err := config.Example[Config](serviceName)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"GATEWAY_ENV=\n",
		"GATEWAY_HTTP_ADDR=:8080\n",
		"GATEWAY_ADMIN_ADDR=:9090\n",
		"GATEWAY_CATALOG_URL=\n",
		"GATEWAY_CATALOG_TIMEOUT=800ms\n",
		"GATEWAY_CATALOG_MAX_IN_FLIGHT=200\n",
		"GATEWAY_CONTENT_URL=\n",
		"GATEWAY_USER_URL=\n",
		"GATEWAY_USER_TIMEOUT=5s\n",
		"GATEWAY_USER_MAX_IN_FLIGHT=50\n",
		"GATEWAY_USER_JWKS_URL=\n",
		"GATEWAY_USER_ADMIN_JWKS_URL=\n",
		"GATEWAY_SERVICE_KEY_FILE=\n",
		"GATEWAY_CSRF_KEYS_FILE=\n",
		"GATEWAY_CACHE_URL_FILE=\n",
		"GATEWAY_UNLEASH_URL=\n",
		"GATEWAY_UNLEASH_TOKEN_FILE=\n",
		"GATEWAY_EDGE_SECRET_FILE=\n",
		"GATEWAY_SHUTDOWN_TIMEOUT=27s\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("example lacks %q:\n%s", want, out)
		}
	}
}

func TestProbeTargetUsesLoopbackForAWildcardAddress(t *testing.T) {
	for addr, want := range map[string]string{
		":9090":          "http://127.0.0.1:9090/readyz",
		"0.0.0.0:9090":   "http://127.0.0.1:9090/readyz",
		"localhost:9090": "http://localhost:9090/readyz",
	} {
		got, err := readyzURL(addr)
		if err != nil || got != want {
			t.Errorf("readyzURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
	if _, err := readyzURL("no-port"); err == nil {
		t.Error("readyzURL accepted an address without a port")
	}
}
