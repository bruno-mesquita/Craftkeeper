package httpapi_test

import (
	"net/http"
	"testing"
	"time"
)

func TestRestartScheduleContract(t *testing.T) {
	c := newServer(t)
	res, body := c.do("GET", "/api/v1/servers/ABCDEFGHIJKLMNOPQRSTUVWXYZ/restart-schedule", nil, nil)
	expect(t, res, body, http.StatusUnauthorized, "unauthenticated")

	c.setupAndLogin()
	id, _ := c.createServer()
	path := "/api/v1/servers/" + id + "/restart-schedule"

	// Never set: off, without time or zone.
	res, body = c.do("GET", path, nil, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["enabled"] != false || body["time"] != nil || body["timezone"] != nil || body["next_run_at"] != nil {
		t.Fatalf("default schedule: %v", body)
	}

	on := map[string]any{"enabled": true, "time": "05:00", "timezone": "America/Sao_Paulo"}
	res, body = c.do("PUT", path, on, nil)
	expect(t, res, body, http.StatusOK, "")
	next, err := time.Parse(time.RFC3339, stringField(body, "next_run_at"))
	if body["enabled"] != true || body["time"] != "05:00" || body["timezone"] != "America/Sao_Paulo" || err != nil ||
		!next.After(time.Now()) || next.After(time.Now().Add(24*time.Hour)) || next.UTC().Hour() != 8 || next.Minute() != 0 {
		t.Fatalf("enabled schedule: %v (%v)", body, err)
	}
	res, body = c.do("GET", path, nil, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["enabled"] != true || body["time"] != "05:00" {
		t.Fatalf("stored schedule: %v", body)
	}

	// Off keeps the time and zone.
	res, body = c.do("PUT", path, map[string]any{"enabled": false, "time": "05:00", "timezone": "America/Sao_Paulo"}, nil)
	expect(t, res, body, http.StatusOK, "")
	if body["enabled"] != false || body["time"] != "05:00" || body["timezone"] != "America/Sao_Paulo" || body["next_run_at"] != nil {
		t.Fatalf("disabled schedule: %v", body)
	}

	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"time": "05:00", "timezone": "UTC"}, "enabled"},
		{map[string]any{"enabled": true, "timezone": "UTC"}, "time"},
		{map[string]any{"enabled": true, "time": "05:00"}, "timezone"},
		{map[string]any{"enabled": true, "time": "24:00", "timezone": "UTC"}, "time"},
		{map[string]any{"enabled": true, "time": "5:00", "timezone": "UTC"}, "time"},
		{map[string]any{"enabled": true, "time": "05:00", "timezone": "Mars/Olympus"}, "timezone"},
		{map[string]any{"enabled": true, "time": "05:00", "timezone": "Local"}, "timezone"},
	} {
		res, body = c.do("PUT", path, tc.body, nil)
		expect(t, res, body, http.StatusUnprocessableEntity, "validation_failed")
		if e, _ := body["error"].(map[string]any); e["field"] != tc.field {
			t.Errorf("%v: field %v, want %s", tc.body, e["field"], tc.field)
		}
	}

	csrf := c.csrf
	c.csrf = ""
	res, body = c.do("PUT", path, on, nil)
	expect(t, res, body, http.StatusForbidden, "csrf_invalid")
	c.csrf = csrf

	res, body = c.do("PUT", "/api/v1/servers/ZZZZZZZZZZZZZZZZZZZZZZZZZZ/restart-schedule", on, nil)
	expect(t, res, body, http.StatusNotFound, "not_found")
	res, body = c.do("GET", "/api/v1/servers/not-an-id/restart-schedule", nil, nil)
	expect(t, res, body, http.StatusNotFound, "not_found")

	expectAudited(t, c, "server.restart_schedule")
}

func stringField(body map[string]any, key string) string {
	s, _ := body[key].(string)
	return s
}
