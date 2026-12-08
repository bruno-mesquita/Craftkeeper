package httpapi_test

import (
	"net/http"
	"testing"
)

func TestIntegrationSummary(t *testing.T) {
	c := newServer(t)
	bearer := func(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

	res, body := c.do("GET", "/api/v1/integration/summary", nil, nil)
	expect(t, res, body, http.StatusUnauthorized, "unauthenticated")
	res, body = c.do("GET", "/api/v1/integration/summary", nil, bearer("wrong"))
	expect(t, res, body, http.StatusUnauthorized, "unauthenticated")

	// A session does not open it, and the token opens nothing else.
	c.setupAndLogin()
	res, body = c.do("GET", "/api/v1/integration/summary", nil, nil)
	expect(t, res, body, http.StatusUnauthorized, "unauthenticated")
	anon := newServer(t)
	res, body = anon.do("GET", "/api/v1/servers", nil, bearer(integrationToken))
	expect(t, res, body, http.StatusUnauthorized, "unauthenticated")

	id, _ := c.createServer()
	res, body = c.do("GET", "/api/v1/integration/summary", nil, bearer(integrationToken))
	expect(t, res, body, http.StatusOK, "")
	if _, ok := body["collected_at"].(string); !ok || body["metrics_available"] != true {
		t.Fatalf("summary = %v", body)
	}
	list, _ := body["servers"].([]any)
	if len(list) != 1 {
		t.Fatalf("servers = %v", body["servers"])
	}
	s := list[0].(map[string]any)
	for _, k := range []string{"name", "loader", "version", "status", "port", "memory_mb", "cpu_cores", "crash", "modpack", "players", "container"} {
		if _, ok := s[k]; !ok {
			t.Fatalf("server missing %q: %v", k, s)
		}
	}
	if s["id"] != id {
		t.Fatalf("id = %v, want %s", s["id"], id)
	}
	if s["status"] == "running" && s["players"] == nil {
		t.Fatalf("running server without players: %v", s)
	}
}

func TestIntegrationSummaryDisabled(t *testing.T) {
	c := newServerFull(t, stubContainers{}, "")
	res, body := c.do("GET", "/api/v1/integration/summary", nil, map[string]string{"Authorization": "Bearer "})
	expect(t, res, body, http.StatusNotFound, "not_found")
}
