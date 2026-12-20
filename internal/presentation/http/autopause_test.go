package httpapi_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

func TestAutoPauseContract(t *testing.T) {
	c := newServer(t)
	res, body := c.do("PUT", "/api/v1/servers/ABCDEFGHIJKLMNOPQRSTUVWXYZ/auto-pause", map[string]bool{"enabled": true}, nil)
	expect(t, res, body, http.StatusUnauthorized, "unauthenticated")
	c.setupAndLogin()
	id, dir := c.createServer()
	path := "/api/v1/servers/" + id + "/auto-pause"

	res, body = c.do("GET", "/api/v1/servers/"+id, nil, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["auto_pause"] != false || body["paused"] != false {
		t.Fatalf("new server = %v", body)
	}
	container := body["container_id"]

	res, body = c.do("PUT", path, map[string]bool{"enabled": true}, map[string]string{"X-CSRF-Token": "wrong"})
	expect(t, res, body, http.StatusForbidden, "csrf_invalid")
	res, body = c.do("PUT", path, map[string]any{}, nil)
	expect(t, res, body, http.StatusUnprocessableEntity, "validation_failed")
	res, body = c.do("PUT", "/api/v1/servers/not-an-id/auto-pause", map[string]bool{"enabled": true}, nil)
	expect(t, res, body, http.StatusNotFound, "not_found")

	res, body = c.do("PUT", path, map[string]bool{"enabled": true}, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["auto_pause"] != true || body["status"] != "stopped" || body["container_id"] == container {
		t.Fatalf("after enabling = %v", body)
	}

	res, body = c.do("POST", "/api/v1/servers/"+id+"/start", nil, nil)
	expect(t, res, body, http.StatusOK, "")
	res, body = c.do("PUT", path, map[string]bool{"enabled": false}, nil)
	expect(t, res, body, http.StatusConflict, "server_running")

	// Frozen by the game image: still running, reported paused, and not pinged.
	if err := os.WriteFile(filepath.Join(dir, domain.PropertiesFile), []byte("max-players=10\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, domain.PausedFile), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	res, body = c.do("GET", "/api/v1/servers/"+id, nil, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["status"] != "running" || body["paused"] != true {
		t.Fatalf("paused server = %v", body)
	}
	c.pinger.mu.Lock()
	c.pinger.port = 0
	c.pinger.mu.Unlock()
	res, body = c.do("GET", "/api/v1/servers/"+id+"/players/online", nil, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["online"] != float64(0) || body["max"] != float64(10) || len(body["players"].([]any)) != 0 {
		t.Fatalf("online while paused = %v", body)
	}
	c.pinger.mu.Lock()
	defer c.pinger.mu.Unlock()
	if c.pinger.port != 0 {
		t.Fatal("a paused game must not be pinged: the connection would wake it")
	}
}
