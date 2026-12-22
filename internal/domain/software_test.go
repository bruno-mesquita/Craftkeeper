package domain

import (
	"testing"
	"time"
)

func TestSoftwareFor(t *testing.T) {
	for _, l := range []string{"vanilla", "fabric", "forge", "neoforge", "pumpkin"} {
		if sw, err := SoftwareFor(l); err != nil || sw.Loader != l {
			t.Errorf("%q: %+v, %v", l, sw, err)
		}
	}
	for _, l := range []string{"", "paper", "Forge", "forge "} {
		if _, err := SoftwareFor(l); err == nil {
			t.Errorf("%q accepted", l)
		}
	}
}

// Every software must answer everything the services ask about it.
func TestSoftwareIsComplete(t *testing.T) {
	for _, sw := range AllSoftware() {
		if sw.Name == "" || sw.Family == "" || sw.Config.Path == "" || sw.Config.format == nil || sw.banTime == "" {
			t.Errorf("%s: incomplete: %+v", sw.Loader, sw)
		}
		for s := SettingWorld; s <= SettingOpLevel; s++ {
			if sw.Config.keys[s] == "" {
				t.Errorf("%s: setting %d has no key", sw.Loader, s)
			}
		}
	}
}

func TestBanTimestamp(t *testing.T) {
	at := time.Date(2026, 12, 22, 7, 0, 0, 0, time.FixedZone("", -3*3600))
	for loader, want := range map[string]string{LoaderForge: "2026-12-22 10:00:00 +0000", LoaderPumpkin: "2026-12-22 10:00:00+00:00"} {
		sw, _ := SoftwareFor(loader)
		if got := sw.BanTimestamp(at); got != want {
			t.Errorf("%s: %q, want %q", loader, got, want)
		}
	}
}

func TestPlayerFile(t *testing.T) {
	for loader, want := range map[string]string{LoaderVanilla: "ops.json", LoaderPumpkin: "data/ops.json"} {
		sw, _ := SoftwareFor(loader)
		if got := sw.PlayerFile(OpsFile); got != want {
			t.Errorf("%s: %q", loader, got)
		}
	}
}

func TestImageFor(t *testing.T) {
	for want, x := range map[string]Server{
		Java17:          {Loader: LoaderForge, Version: "1.20.1", LoaderVersion: "47.3.0"},
		Java25:          {Loader: LoaderVanilla, Version: MinecraftLatest},
		"pumpkin-0.3.0": {Loader: LoaderPumpkin, Version: "26.4", LoaderVersion: "0.3.0"},
	} {
		if got := ImageFor(x); got != want {
			t.Errorf("%+v: %q, want %q", x, got, want)
		}
	}
}
