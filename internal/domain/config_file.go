package domain

import "strings"

// Setting is a server setting the panel itself reads or changes, whatever the software calls it.
type Setting int

const (
	SettingWorld Setting = iota + 1 // world directory
	SettingSeed                     // seed of a new world; empty = random
	SettingWhitelist
	SettingEnforceWhitelist
	SettingOnlineMode
	SettingMaxPlayers
	SettingOpLevel // permission level of new operators
)

// ConfigFormat reads and rewrites single values of a configuration file's text.
type ConfigFormat interface {
	// Get returns the value of key; false when the file does not set it.
	Get(content, key string) (string, bool)
	// Set replaces the value of key, or adds it, and leaves the rest of the text untouched.
	// The new value has the type (text, number or boolean) that kind tells.
	Set(content, key, value string, kind ValueKind) (string, error)
}

// ValueKind tells formats with typed values how to write one.
type ValueKind int

const (
	ValueText    ValueKind = iota
	ValueLiteral           // number or boolean
)

// ConfigFile is the main configuration file of a server software.
type ConfigFile struct {
	Path   string // relative to the server directory
	format ConfigFormat
	keys   map[Setting]string
}

// Get returns a setting from the file's content; false when the file does not set it.
func (c ConfigFile) Get(content string, s Setting) (string, bool) {
	v, ok := c.format.Get(content, c.keys[s])
	return strings.TrimSpace(v), ok
}

// SetText stores a text setting in the file's content.
func (c ConfigFile) SetText(content string, s Setting, value string) (string, error) {
	return c.format.Set(content, c.keys[s], value, ValueText)
}

// SetBool stores an on/off setting in the file's content.
func (c ConfigFile) SetBool(content string, s Setting, on bool) (string, error) {
	value := "false"
	if on {
		value = "true"
	}
	return c.format.Set(content, c.keys[s], value, ValueLiteral)
}

// World is the world directory named by the file's content ("world" by default), as a clean
// path relative to the server directory.
func (c ConfigFile) World(content string) (string, error) {
	name, ok := c.Get(content, SettingWorld)
	if !ok {
		// Not set, or set in a way we cannot read? Set refuses the second: guessing "world"
		// would delete or replace the wrong directory.
		if _, err := c.SetText(content, SettingWorld, "world"); err != nil {
			return "", err
		}
	}
	if name == "" {
		name = "world"
	}
	field := c.keys[SettingWorld]
	p, err := CleanServerPath(field, name)
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", &ValidationError{Field: field, Message: "the world must be a directory inside the server"}
	}
	return p, nil
}

// OpLevel is the permission level the game gives new operators (1–4).
func (c ConfigFile) OpLevel(content string) int {
	switch v, _ := c.Get(content, SettingOpLevel); v {
	case "1":
		return 1
	case "2":
		return 2
	case "3":
		return 3
	}
	return DefaultOpLevel
}

// propertiesFormat is Java's server.properties.
type propertiesFormat struct{}

func (propertiesFormat) Get(content, key string) (string, bool) { return PropertyValue(content, key) }

func (propertiesFormat) Set(content, key, value string, _ ValueKind) (string, error) {
	return SetProperty(content, key, value), nil
}
