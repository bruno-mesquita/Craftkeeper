package httpapi_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Pumpkin server through the API: created like any other, with its own files behind the
// same routes, and without what it does not support.
func TestPumpkinContract(t *testing.T) {
	c := newServer(t)
	c.setupAndLogin()

	res, body := c.do("GET", "/api/v1/installers/pumpkin/versions/26.4", nil, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["recommended"] != "0.3.0" {
		t.Fatalf("builds = %v", body)
	}

	req := validServer("Pumpkin")
	req["loader"], req["version"] = "pumpkin", "26.3"
	res, body = c.do("POST", "/api/v1/servers", req, nil)
	expect(t, res, body, http.StatusUnprocessableEntity, "validation_failed")
	req["version"] = "26.4"
	srv := c.createAndWait(req)
	if srv["loader"] != "pumpkin" || srv["version"] != "26.4" || srv["loader_version"] != "0.3.0" {
		t.Fatalf("server = %v", srv)
	}
	id := srv["id"].(string)
	base := "/api/v1/servers/" + id
	dir := filepath.Join(c.serversDir, id)
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}

	res, body = c.do("PUT", base+"/auto-pause", map[string]bool{"enabled": true}, nil)
	expect(t, res, body, http.StatusConflict, "auto_pause_unsupported")
	res, body = c.do("GET", base+"/mods", nil, nil)
	expect(t, res, body, http.StatusConflict, "mods_unsupported")
	res, body = c.do("POST", base+"/version", map[string]string{"loader": "vanilla"}, nil)
	expect(t, res, body, http.StatusConflict, "software_incompatible")

	// Stopped: the lists live in data/, with the dates Pumpkin can read.
	res, body = c.do("POST", base+"/players/bans", map[string]string{"name": "Notch"}, nil)
	expect(t, res, body, http.StatusNoContent, "")
	res, body = c.do("POST", base+"/players/ops", map[string]string{"name": "Notch"}, nil)
	expect(t, res, body, http.StatusNoContent, "")
	if bans := read("data/banned-players.json"); !strings.Contains(bans, `+00:00"`) || !strings.Contains(read("data/ops.json"), notchUUID) {
		t.Fatalf("bans = %s, ops = %s", bans, read("data/ops.json"))
	}

	// Running: "whitelist on" is forgotten on restart, so the file is changed too.
	res, body = c.do("POST", base+"/start", nil, nil)
	expect(t, res, body, http.StatusOK, "")
	res, body = c.do("PUT", base+"/players/whitelist", map[string]bool{"enabled": true}, nil)
	expect(t, res, body, http.StatusNoContent, "")
	if got := strings.Join(c.console.sent(), "|"); got != "whitelist on" {
		t.Fatalf("console = %q", got)
	}
	if conf := read("pumpkin.toml"); !strings.Contains(conf, "white_list = true\n") || !strings.Contains(conf, "enforce_whitelist = true\n") {
		t.Fatalf("pumpkin.toml = %s", conf)
	}
	res, body = c.do("GET", base+"/players", nil, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["whitelist"].(map[string]any)["enabled"] != true || len(body["banned_players"].([]any)) != 1 {
		t.Fatalf("players = %v", body)
	}

	// A file the panel cannot edit: refused before the game is told anything.
	if err := os.WriteFile(filepath.Join(dir, "pumpkin.toml"), []byte("white_list = '\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	res, body = c.do("PUT", base+"/players/whitelist", map[string]bool{"enabled": false}, nil)
	expect(t, res, body, http.StatusUnprocessableEntity, "validation_failed")
	if got := strings.Join(c.console.sent(), "|"); got != "whitelist on" {
		t.Fatalf("console = %q", got)
	}
}
