package domain

import (
	"strings"
	"testing"
)

// Both formats honor the same contract: what is set is read back, other lines stay.
func TestConfigFileContract(t *testing.T) {
	for _, sw := range AllSoftware() {
		for _, value := range []string{"", "plain", "-42", `say "hi" = # 🌱`} {
			content, err := sw.Config.SetText("# mine\n", SettingSeed, value)
			if err != nil {
				t.Fatalf("%s: %v", sw.Loader, err)
			}
			if got, ok := sw.Config.Get(content, SettingSeed); !ok || got != value {
				t.Errorf("%s: %q read back as %q, %v from %q", sw.Loader, value, got, ok, content)
			}
			if !strings.Contains(content, "# mine\n") {
				t.Errorf("%s: comment lost: %q", sw.Loader, content)
			}
		}
		content, err := sw.Config.SetBool("", SettingWhitelist, false)
		if err == nil {
			content, err = sw.Config.SetBool(content, SettingWhitelist, true)
		}
		if v, _ := sw.Config.Get(content, SettingWhitelist); err != nil || v != "true" || strings.Count(content, "true") != 1 {
			t.Errorf("%s: whitelist = %q in %q, %v", sw.Loader, v, content, err)
		}
		if _, ok := sw.Config.Get("", SettingOnlineMode); ok {
			t.Errorf("%s: an empty file sets nothing", sw.Loader)
		}
	}
}

func TestConfigWorld(t *testing.T) {
	java, _ := SoftwareFor(LoaderVanilla)
	pumpkin, _ := SoftwareFor(LoaderPumpkin)
	for _, tc := range []struct {
		sw            Software
		content, want string // want "" = refused
	}{
		{java, "", "world"},
		{java, "level-name=\n", "world"},
		{java, "level-name=survival\r\n", "survival"},
		{java, "level-name= maps/one/ \n", "maps/one"},
		{java, "motd=x\nlevel-name=./w//x\n", "w/x"},
		{java, "level-name=../up\n", ""},
		{java, "level-name=.\n", ""},
		{java, "level-name=/\n", ""},
		{java, "level-name=a\\\\b\n", ""},
		{pumpkin, "", "world"},
		{pumpkin, "default_level_name = \"survival\"\n", "survival"},
		{pumpkin, "default_level_name = \"../up\"\n", ""},
		{pumpkin, "[x]\ndefault_level_name = \"other\"\n", "world"},
		{pumpkin, "default_level_name = \"\"\"island\"\"\"\n", ""}, // unreadable is not "unset"
		{pumpkin, "default_level_name = '\n", ""},
	} {
		got, err := tc.sw.Config.World(tc.content)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s %q: %q, %v", tc.sw.Loader, tc.content, got, err)
		}
	}
}

func TestConfigOpLevel(t *testing.T) {
	java, _ := SoftwareFor(LoaderVanilla)
	for props, want := range map[string]int{"": 4, "op-permission-level=2\n": 2, "op-permission-level=9\n": 4, "op-permission-level=1\r\n": 1} {
		if got := java.Config.OpLevel(props); got != want {
			t.Errorf("%q: %d", props, got)
		}
	}
	pumpkin, _ := SoftwareFor(LoaderPumpkin)
	if got := pumpkin.Config.OpLevel("op_permission_level = 3 # admins\n"); got != 3 {
		t.Errorf("pumpkin: %d", got)
	}
}

const sampleTOML = `seed = "17"
packs = [
  "online_mode = 1",
]
note = """
[networking.java]
max_players = 1
"""

[networking.java] # players
max_players = 20 # limit
motd = "a \"b\" # c"

[networking.bedrock]
max_players = 1000
`

func TestTOML(t *testing.T) {
	var f tomlFormat
	for key, want := range map[string]string{"seed": "17", "networking.java.max_players": "20",
		"networking.java.motd": `a "b" # c`, "networking.bedrock.max_players": "1000"} {
		if got, ok := f.Get(sampleTOML, key); !ok || got != want {
			t.Errorf("%s = %q, %v; want %q", key, got, ok, want)
		}
	}
	for _, key := range []string{"max_players", "online_mode", "packs", "note", "networking.max_players", "networking.java.seed"} {
		if got, ok := f.Get(sampleTOML, key); ok {
			t.Errorf("%s read as %q", key, got)
		}
	}
	for _, tc := range []struct {
		key, value string
		kind       ValueKind
		old, new   string // the only change expected in the sample
	}{
		{"networking.java.max_players", "5", ValueLiteral, "= 20 # limit", "= 5 # limit"},
		{"networking.java.motd", `x\y`, ValueText, `"a \"b\" # c"`, `"x\\y"`},
		{"white_list", "true", ValueLiteral, `seed = "17"`, "white_list = true\nseed = \"17\""},
		{"networking.java.online_mode", "false", ValueLiteral, "# players\n", "# players\nonline_mode = false\n"},
		{"pvp.enabled", "false", ValueLiteral, "max_players = 1000\n", "max_players = 1000\n\n[pvp]\nenabled = false\n"},
	} {
		got, err := f.Set(sampleTOML, tc.key, tc.value, tc.kind)
		if want := strings.Replace(sampleTOML, tc.old, tc.new, 1); err != nil || got != want {
			t.Errorf("Set %s: %v\n%s", tc.key, err, got)
		}
	}
	for _, key := range []string{"packs", "note"} {
		if _, err := f.Set(sampleTOML, key, "x", ValueText); err == nil {
			t.Errorf("%s: a value that cannot be read was rewritten", key)
		}
	}
	if got, err := f.Set("a = 1\r\nb = 2\r\n", "a", "3", ValueLiteral); err != nil || got != "a = 3\r\nb = 2\r\n" {
		t.Errorf("CRLF: %q, %v", got, err)
	}
}

// Valid TOML the game does not write: read it when possible, and never break the file.
func TestTOMLHandEdited(t *testing.T) {
	var f tomlFormat
	for _, tc := range []struct{ content, key, want string }{
		{"[networking]\njava.max_players = 50\n", "networking.java.max_players", "50"},
		{"pvp . enabled = true\n", "pvp.enabled", "true"},
		{"[ networking . \"java\" ]\nmax_players = 50\n", "networking.java.max_players", "50"},
		{"a = [\n  [\"]\"], # ]\n  [\"x\"],\n]\nseed = 7\n", "seed", "7"},
	} {
		if got, ok := f.Get(tc.content, tc.key); !ok || got != tc.want {
			t.Errorf("Get %q = %q, %v", tc.content, got, ok)
		}
		got, err := f.Set(tc.content, tc.key, "9", ValueLiteral)
		if want := strings.Replace(tc.content, "= "+tc.want, "= 9", 1); err != nil || got != want {
			t.Errorf("Set %q = %q, %v", tc.content, got, err)
		}
	}
	for content, key := range map[string]string{
		"pvp = { enabled = true }\n":            "pvp.enabled",
		"[networking]\njava.motd = \"x\"\n":     "networking.java.max_players",
		"networking.java.motd = \"x\"\n":        "networking.java.max_players",
		"[networking]\njava = { motd = \"x\" }": "networking.java.max_players",
		"seed = '\n":                            "seed",
		"seed = ' # x\n":                        "seed",
		"seed = 'abc\n":                         "seed",
		"seed = \"\n":                           "seed",
		"seed = \"abc\\\n":                      "seed",
		"seed =\n":                              "seed",
	} {
		if got, ok := f.Get(content, key); ok {
			t.Errorf("Get %q = %q", content, got)
		}
		if got, err := f.Set(content, key, "9", ValueLiteral); err == nil {
			t.Errorf("Set %q = %q, want a refusal", content, got)
		}
	}
}
