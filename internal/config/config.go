// Package config loads runtime configuration from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Config is the complete runtime configuration of the panel.
type Config struct {
	// Listen holds one or more host:port addresses to bind.
	Listen       []string
	DataDir      string
	DockerSocket string
	LogLevel     slog.Level
	// GamePorts is the inclusive range of host TCP ports given to game servers.
	GamePorts PortRange
	// SecureCookie marks the session cookie Secure on every response, for a panel served over
	// HTTPS by a proxy on loopback (tailscale serve). Without it, only TLS requests get it.
	SecureCookie bool
	// IntegrationToken enables GET /api/v1/integration/summary for local tools that send it as
	// a Bearer token. Empty disables the endpoint.
	IntegrationToken string
	// DiscordStatusWebhook is the Discord webhook URL where the panel keeps a status message of
	// every server up to date. Empty disables it. It holds the webhook's token: never log it.
	DiscordStatusWebhook string
}

// PortRange is an inclusive range of TCP ports.
type PortRange struct{ First, Last int }

func (r PortRange) Contains(port int) bool { return port >= r.First && port <= r.Last }

const (
	defaultListen       = "127.0.0.1:8090"
	defaultDataDir      = "/var/lib/craftkeeper"
	defaultDockerSocket = "/var/run/docker.sock"
	// Crafty already uses 25500–25600 on mesquita-server.
	defaultGamePorts = "25601-25700"
	// minIntegrationTokenLen keeps the integration token out of reach of guessing.
	minIntegrationTokenLen = 32
)

// Load reads configuration through getenv (os.Getenv in production) and validates it.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		DataDir:      valueOr(getenv("DATA_DIR"), defaultDataDir),
		DockerSocket: valueOr(getenv("DOCKER_SOCKET"), defaultDockerSocket),
	}

	for _, addr := range strings.Split(valueOr(getenv("LISTEN"), defaultListen), ",") {
		addr = strings.TrimSpace(addr)
		if addr == "" {
			continue
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil || port == "" {
			return Config{}, fmt.Errorf("LISTEN: invalid address %q (want host:port)", addr)
		}
		if host == "" {
			return Config{}, fmt.Errorf("LISTEN: address %q must name an explicit interface IP", addr)
		}
		cfg.Listen = append(cfg.Listen, addr)
	}
	if len(cfg.Listen) == 0 {
		return Config{}, fmt.Errorf("LISTEN: no address configured")
	}

	if !filepath.IsAbs(cfg.DataDir) {
		return Config{}, fmt.Errorf("DATA_DIR: must be an absolute path, got %q", cfg.DataDir)
	}
	if !filepath.IsAbs(cfg.DockerSocket) {
		return Config{}, fmt.Errorf("DOCKER_SOCKET: must be an absolute path, got %q", cfg.DockerSocket)
	}

	ports, err := parsePortRange(valueOr(getenv("GAME_PORTS"), defaultGamePorts))
	if err != nil {
		return Config{}, fmt.Errorf("GAME_PORTS: %w", err)
	}
	cfg.GamePorts = ports
	for _, addr := range cfg.Listen {
		_, p, _ := net.SplitHostPort(addr)
		if port, err := strconv.Atoi(p); err == nil && cfg.GamePorts.Contains(port) {
			return Config{}, fmt.Errorf("GAME_PORTS: range includes the panel port %d", port)
		}
	}

	if v := strings.TrimSpace(getenv("SECURE_COOKIE")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("SECURE_COOKIE: invalid boolean %q (want true or false)", v)
		}
		cfg.SecureCookie = b
	}

	cfg.IntegrationToken = strings.TrimSpace(getenv("INTEGRATION_TOKEN"))
	if n := len(cfg.IntegrationToken); n > 0 && n < minIntegrationTokenLen {
		return Config{}, fmt.Errorf("INTEGRATION_TOKEN: must be at least %d characters (e.g. openssl rand -hex 32)", minIntegrationTokenLen)
	}

	cfg.DiscordStatusWebhook = strings.TrimSpace(getenv("DISCORD_STATUS_WEBHOOK"))
	if cfg.DiscordStatusWebhook != "" && !validDiscordWebhook(cfg.DiscordStatusWebhook) {
		// The value holds a secret: it is not repeated in the error.
		return Config{}, fmt.Errorf("DISCORD_STATUS_WEBHOOK: must be a Discord webhook URL (https://discord.com/api/webhooks/<id>/<token>)")
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(valueOr(getenv("LOG_LEVEL"), "info"))); err != nil {
		return Config{}, fmt.Errorf("LOG_LEVEL: %w", err)
	}
	return cfg, nil
}

// DatabasePath is the SQLite file inside the data directory.
func (c Config) DatabasePath() string { return filepath.Join(c.DataDir, "database.sqlite") }

// ServersDir holds one data directory per game server.
func (c Config) ServersDir() string { return filepath.Join(c.DataDir, "servers") }

// BackupsDir holds the backup archives, one directory per game server.
func (c Config) BackupsDir() string { return filepath.Join(c.DataDir, "backups") }

// parsePortRange parses "first-last" (or a single port) within 1024–65535.
func parsePortRange(s string) (PortRange, error) {
	a, b, found := strings.Cut(s, "-")
	if !found {
		b = a
	}
	first, err1 := strconv.Atoi(strings.TrimSpace(a))
	last, err2 := strconv.Atoi(strings.TrimSpace(b))
	if err1 != nil || err2 != nil {
		return PortRange{}, fmt.Errorf("invalid range %q (want first-last, e.g. 25601-25700)", s)
	}
	if first < 1024 || last > 65535 || first > last {
		return PortRange{}, fmt.Errorf("invalid range %q (ports must be 1024-65535, first <= last)", s)
	}
	return PortRange{First: first, Last: last}, nil
}

var (
	discordHosts       = map[string]bool{"discord.com": true, "discordapp.com": true, "ptb.discord.com": true, "canary.discord.com": true}
	discordWebhookPath = regexp.MustCompile(`^/api/webhooks/[0-9]{1,20}/[A-Za-z0-9_-]{1,100}$`)
)

// validDiscordWebhook accepts only Discord's own webhook URLs, so the panel posts nowhere else.
func validDiscordWebhook(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && discordHosts[u.Host] && u.User == nil &&
		u.RawQuery == "" && u.Fragment == "" && u.RawPath == "" && discordWebhookPath.MatchString(u.Path)
}

func valueOr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}
