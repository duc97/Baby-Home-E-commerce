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
		"CATALOG_ENV=\n",
		"CATALOG_HTTP_ADDR=:8080\n",
		"CATALOG_ADMIN_ADDR=:9090\n",
		"CATALOG_DATABASE_URL_FILE=\n",
		"CATALOG_USER_ADMIN_JWKS_URL=\n",
		"CATALOG_LOG_LEVEL=info\n",
		"CATALOG_SHUTDOWN_TIMEOUT=20s\n",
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
		"10.0.0.5:9191":  "http://10.0.0.5:9191/readyz",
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
