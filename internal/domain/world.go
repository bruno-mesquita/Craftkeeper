package domain

// OpsFile lists a server's operators.
const OpsFile = "ops.json"

// LevelDatFile marks the root of a Minecraft world.
const LevelDatFile = "level.dat"

// WorldStagingPrefix names the directory an imported world is unpacked into, in the server
// directory. It is a temporary name: backups skip it and startup removes leftovers.
const WorldStagingPrefix = ".craftkeeper-tmp-world-"

// DefaultOpLevel is the permission level the game gives a new operator when
// configuration file does not set one.
const DefaultOpLevel = 4

// Operator is an entry of ops.json.
type Operator struct {
	UUID                string `json:"uuid"`
	Name                string `json:"name"`
	Level               int    `json:"level"`
	BypassesPlayerLimit bool   `json:"bypassesPlayerLimit"`
}

// ValidateSeed accepts a world seed as typed in the configuration file: one line, at most 64
// characters, no control characters. Empty means a random seed.
func ValidateSeed(seed string) error {
	if len(seed) > 64 {
		return &ValidationError{Field: "seed", Message: "the seed is too long"}
	}
	for _, r := range seed {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return &ValidationError{Field: "seed", Message: "the seed must not contain control characters or backslashes"}
		}
	}
	return nil
}
