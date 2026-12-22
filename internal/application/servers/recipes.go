package servers

import (
	"strings"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

// serverEnv is the environment of x's container.
func serverEnv(x domain.Server, cfKey string) []string {
	if x.Loader == domain.LoaderPumpkin {
		return []string{} // Pumpkin is configured by its file alone
	}
	return minecraftEnv(x, cfKey)
}

// initialFiles are the text files a new server directory starts with, by relative path.
func initialFiles(x domain.Server) map[string]string {
	if x.Loader == domain.LoaderPumpkin {
		return map[string]string{
			"pumpkin.toml": pumpkinConfig,
			// Makes the directory of the player lists exist before the first start.
			"data/" + domain.WhitelistFile: "[]\n",
		}
	}
	return map[string]string{domain.ModpackSupportedFile: ""}
}

// pumpkinConfig is where a Pumpkin server departs from Pumpkin's defaults; the game adds every
// other setting on its first start. Bedrock is off because only the Java port is published.
// Telemetry is opt-in here. Worlds are stored like the official server does (Anvil, zlib), so
// they can be imported and downloaded without conversion.
const pumpkinConfig = `favicon_path = "server-icon.png"

[logging]
color = false

[commands]
use_tty = false

[networking.java]
max_players = 20

[networking.bedrock]
enabled = false

[networking.bedrock.authentication]
enabled = false

[networking.bedrock.nethernet]
enabled = false

[world.chunk]
type = "anvil"

[world.chunk.compression]
algorithm = "ZLib"
level = 6

[telemetry]
enabled = false
`

// loaderVersionEnv names the variable that pins each loader's build in the game image.
var loaderVersionEnv = map[string]string{
	domain.LoaderFabric:   "FABRIC_LOADER_VERSION",
	domain.LoaderForge:    "FORGE_VERSION",
	domain.LoaderNeoForge: "NEOFORGE_VERSION",
}

// cfDownloadsDir is where a CurseForge pack's game image looks for the mods whose authors
// forbid downloads by third parties: the user uploads them there through the file manager.
const cfDownloadsDir = "/data/downloads"

// minecraftEnv configures the game image (itzg/minecraft-server) for x. The heap follows the
// container memory limit (MaxRAMPercentage), so changing the limit takes effect on the next
// start without recreating the container. The console uses stdin, so RCON stays off.
// Modded servers pin their loader build: without it the image would pick the newest one on
// every start and could upgrade the loader under the installed mods. A catalog modpack pins
// its version instead, and the image installs the pack (and its loader) on start; when the
// version changes it removes the previous version's files, never the world. cfKey is only
// used by CurseForge packs.
//
// With auto-pause the image freezes the game 10 minutes after a start without players and
// 1 hour after the last one leaves (its defaults), and wakes it on a connection attempt. The
// game's watchdog is off, or it would kill the server for the time it spent frozen. Saving
// before the pause needs RCON and is skipped; the game's own autosave (every 5 minutes) has
// written the world long before.
func minecraftEnv(x domain.Server, cfKey string) []string {
	env := []string{
		"EULA=TRUE", // only created after the user accepted the EULA
		"MEMORY=",
		"JVM_XX_OPTS=-XX:MaxRAMPercentage=75",
		"ENABLE_RCON=false",
	}
	if x.AutoPause {
		env = append(env, "ENABLE_AUTOPAUSE=TRUE", "MAX_TICK_TIME=-1")
	}
	switch x.Modpack.Source {
	case domain.ModpackSourceModrinth:
		return append(env, "TYPE=MODRINTH", "VERSION="+x.Version,
			"MODRINTH_MODPACK="+x.Modpack.ProjectID, "MODRINTH_VERSION="+x.Modpack.VersionID)
	case domain.ModpackSourceCurseForge:
		return append(env, "TYPE=AUTO_CURSEFORGE", "CF_API_KEY="+cfKey,
			"CF_SLUG="+x.Modpack.Slug, "CF_FILE_ID="+x.Modpack.VersionID, "CF_DOWNLOADS_REPO="+cfDownloadsDir)
	}
	env = append(env, "TYPE="+strings.ToUpper(x.Loader), "VERSION="+x.Version)
	if name, ok := loaderVersionEnv[x.Loader]; ok {
		env = append(env, name+"="+x.LoaderVersion)
	}
	return env
}
