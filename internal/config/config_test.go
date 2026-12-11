package config

import (
	"log/slog"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Listen) != 1 || c.Listen[0] != "127.0.0.1:8090" {
		t.Fatalf("listen = %v", c.Listen)
	}
	if c.GamePorts != (PortRange{First: 25601, Last: 25700}) || c.ServersDir() != "/var/lib/craftkeeper/servers" {
		t.Fatalf("game ports = %+v, servers dir = %s", c.GamePorts, c.ServersDir())
	}
	if c.DataDir != "/var/lib/craftkeeper" || c.DockerSocket != "/var/run/docker.sock" || c.LogLevel != slog.LevelInfo {
		t.Fatalf("unexpected defaults %+v", c)
	}
}

func TestMultipleListenAddresses(t *testing.T) {
	c, err := Load(env(map[string]string{"LISTEN": "127.0.0.1:8090, 100.126.54.17:8090"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Listen) != 2 || c.Listen[1] != "100.126.54.17:8090" {
		t.Fatalf("listen = %v", c.Listen)
	}
}

func TestInvalidValues(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"no port":       {"LISTEN": "127.0.0.1"},
		"wildcard host": {"LISTEN": ":8090"},
		"relative dir":  {"DATA_DIR": "data"},
		"bad level":     {"LOG_LEVEL": "loud"},
		"ports text":    {"GAME_PORTS": "many"},
		"ports reverse": {"GAME_PORTS": "25700-25601"},
		"ports low":     {"GAME_PORTS": "80-90"},
		"ports high":    {"GAME_PORTS": "65000-70000"},
		"ports overlap": {"GAME_PORTS": "8000-9000"},
		"secure cookie": {"SECURE_COOKIE": "yes please"},
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestGamePorts(t *testing.T) {
	c, err := Load(env(map[string]string{"GAME_PORTS": " 30000 - 30010 "}))
	if err != nil || c.GamePorts != (PortRange{First: 30000, Last: 30010}) {
		t.Fatalf("range = %+v, %v", c.GamePorts, err)
	}
	c, err = Load(env(map[string]string{"GAME_PORTS": "30000"}))
	if err != nil || c.GamePorts != (PortRange{First: 30000, Last: 30000}) {
		t.Fatalf("single port = %+v, %v", c.GamePorts, err)
	}
}

func TestSecureCookie(t *testing.T) {
	if c, err := Load(env(nil)); err != nil || c.SecureCookie {
		t.Fatalf("default = %v, %v", c.SecureCookie, err)
	}
	if c, err := Load(env(map[string]string{"SECURE_COOKIE": " true "})); err != nil || !c.SecureCookie {
		t.Fatalf("true = %v, %v", c.SecureCookie, err)
	}
}

func TestIntegrationToken(t *testing.T) {
	if c, err := Load(env(nil)); err != nil || c.IntegrationToken != "" {
		t.Fatalf("default = %q, %v", c.IntegrationToken, err)
	}
	tok := strings.Repeat("a", 32)
	if c, err := Load(env(map[string]string{"INTEGRATION_TOKEN": " " + tok + " "})); err != nil || c.IntegrationToken != tok {
		t.Fatalf("token = %q, %v", c.IntegrationToken, err)
	}
	if _, err := Load(env(map[string]string{"INTEGRATION_TOKEN": "short"})); err == nil {
		t.Fatal("short token accepted")
	}
}

func TestDiscordStatusWebhook(t *testing.T) {
	if c, err := Load(env(nil)); err != nil || c.DiscordStatusWebhook != "" {
		t.Fatalf("default = %q, %v", c.DiscordStatusWebhook, err)
	}
	for _, ok := range []string{
		"https://discord.com/api/webhooks/1180000000000000001/AbC-d_e",
		"https://discordapp.com/api/webhooks/1/x",
		"https://canary.discord.com/api/webhooks/1/x",
	} {
		if c, err := Load(env(map[string]string{"DISCORD_STATUS_WEBHOOK": " " + ok + " "})); err != nil || c.DiscordStatusWebhook != ok {
			t.Errorf("%s: %q, %v", ok, c.DiscordStatusWebhook, err)
		}
	}
	for _, bad := range []string{
		"http://discord.com/api/webhooks/1/x",
		"https://evil.example/api/webhooks/1/x",
		"https://discord.com.evil.example/api/webhooks/1/x",
		"https://discord.com:8443/api/webhooks/1/x",
		"https://user@discord.com/api/webhooks/1/x",
		"https://discord.com/api/webhooks/1/x?wait=true",
		"https://discord.com/api/webhooks/1/x/slack",
		"https://discord.com/api/webhooks/abc/x",
		"https://discord.com/api/webhooks/1/%2e%2e",
		"discord.com/api/webhooks/1/x",
	} {
		_, err := Load(env(map[string]string{"DISCORD_STATUS_WEBHOOK": bad}))
		if err == nil {
			t.Errorf("%s accepted", bad)
		} else if strings.Contains(err.Error(), "webhooks/1") {
			t.Errorf("error repeats the URL: %v", err)
		}
	}
}
