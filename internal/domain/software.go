package domain

import (
	"strings"
	"time"
)

// Loader identifiers: the server software the panel can install. They are persisted and
// returned by the API.
const (
	LoaderVanilla  = "vanilla"
	LoaderFabric   = "fabric"
	LoaderForge    = "forge"
	LoaderNeoForge = "neoforge"
	LoaderPumpkin  = "pumpkin"
)

// Family groups the software that shares files and world data, so that a server can move from
// one to another in place.
type Family string

const (
	FamilyJava    Family = "java"    // the official server and the mod loaders on top of it
	FamilyPumpkin Family = "pumpkin" // Pumpkin, a server written in Rust
)

// Software describes one kind of game server: what it can do and where it keeps its files.
// Services ask it instead of comparing loader names. How each one is installed is up to
// application/servers (environment, initial files) and the container runtime (image).
type Software struct {
	Loader string
	Name   string // as shown to people
	Family Family

	PinsBuild bool // has builds of its own, one of which is pinned next to the game version
	Mods      bool // loads mods and modpacks from the catalogs
	AutoPause bool // its image can freeze the game while nobody plays

	Config     ConfigFile
	PlayersDir string // directory of the player lists, relative to the server's ("" = its root)
	// WhitelistNotSaved: the "whitelist on" and "off" commands are forgotten on restart
	// unless the configuration file says the same.
	WhitelistNotSaved bool

	banTime string // layout of the dates in the ban lists
}

var javaConfig = ConfigFile{
	Path: PropertiesFile, format: propertiesFormat{},
	keys: map[Setting]string{
		SettingWorld: "level-name", SettingSeed: "level-seed", SettingWhitelist: "white-list",
		SettingEnforceWhitelist: "enforce-whitelist", SettingOnlineMode: "online-mode",
		SettingMaxPlayers: "max-players", SettingOpLevel: "op-permission-level",
	},
}

var pumpkinConfig = ConfigFile{
	Path: "pumpkin.toml", format: tomlFormat{},
	keys: map[Setting]string{
		SettingWorld: "default_level_name", SettingSeed: "seed", SettingWhitelist: "white_list",
		SettingEnforceWhitelist: "enforce_whitelist", SettingOnlineMode: "networking.java.online_mode",
		SettingMaxPlayers: "networking.java.max_players", SettingOpLevel: "op_permission_level",
	},
}

func javaSoftware(loader, name string, modded bool) Software {
	return Software{Loader: loader, Name: name, Family: FamilyJava, PinsBuild: modded, Mods: modded, AutoPause: true,
		Config: javaConfig, banTime: "2006-01-02 15:04:05 -0700"}
}

var software = []Software{
	javaSoftware(LoaderVanilla, "Vanilla", false),
	javaSoftware(LoaderFabric, "Fabric", true),
	javaSoftware(LoaderForge, "Forge", true),
	javaSoftware(LoaderNeoForge, "NeoForge", true),
	{Loader: LoaderPumpkin, Name: "Pumpkin", Family: FamilyPumpkin, PinsBuild: true, Config: pumpkinConfig,
		// Pumpkin ignores a whole ban list when one date has another format.
		PlayersDir: "data", WhitelistNotSaved: true, banTime: "2006-01-02 15:04:05-07:00"},
}

// AllSoftware lists every kind of server the panel can install.
func AllSoftware() []Software { return append([]Software(nil), software...) }

// SoftwareFor returns the software of a loader identifier.
func SoftwareFor(loader string) (Software, error) {
	names := make([]string, len(software))
	for i, sw := range software {
		if sw.Loader == loader {
			return sw, nil
		}
		names[i] = `"` + sw.Loader + `"`
	}
	last := len(names) - 1
	return Software{}, &ValidationError{Field: "loader",
		Message: "must be " + strings.Join(names[:last], ", ") + " or " + names[last]}
}

// CheckSoftwareChange refuses to move a server to software of another family: its settings,
// player lists and world would not follow.
func CheckSoftwareChange(from, to string) error {
	a, err := SoftwareFor(from)
	if err != nil {
		return err
	}
	b, err := SoftwareFor(to)
	if err != nil {
		return err
	}
	if a.Family != b.Family {
		return ErrSoftwareIncompatible
	}
	return nil
}

// PlayerFile is the path of a player list (WhitelistFile, OpsFile…) in the server directory.
func (s Software) PlayerFile(name string) string {
	if s.PlayersDir == "" {
		return name
	}
	return s.PlayersDir + "/" + name
}

// BanTimestamp formats a time the way the software writes "created" in its ban lists.
func (s Software) BanTimestamp(t time.Time) string { return t.UTC().Format(s.banTime) }

// PumpkinReleases are the Pumpkin builds the panel can run, newest first. Each one speaks a
// single game version and needs its image pinned by the container runtime; old ones stay
// listed so that the servers using them can still be recreated.
var PumpkinReleases = []PumpkinRelease{{Build: "0.3.0", Minecraft: "26.4"}}

type PumpkinRelease struct{ Build, Minecraft string }

// ImageFor names the game image a server needs: a Java runtime, or a Pumpkin build. The
// container runtime maps it to a pinned image and refuses names it does not know.
func ImageFor(x Server) string {
	if x.Loader == LoaderPumpkin {
		return PumpkinImage(x.LoaderVersion)
	}
	return JavaFor(x.Version)
}

// PumpkinImage names the game image of a Pumpkin build.
func PumpkinImage(build string) string { return "pumpkin-" + build }
