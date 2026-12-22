package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// tomlFormat reads and edits single values of a TOML file such as pumpkin.toml, line by line.
// Keys are full dotted paths ("networking.java.motd"); the part before the last dot is the
// table. It knows only what the game writes: "[table]" headers and one "key = value" per line.
// Multi-line values are skipped over. What it cannot read is never rewritten, and a key is
// never added where that would define its table twice.
type tomlFormat struct{}

func (tomlFormat) Get(content, key string) (string, bool) {
	at := findTOML(strings.Split(content, "\n"), key)
	if !at.found {
		return "", false
	}
	return parseTOMLScalar(at.value)
}

func (tomlFormat) Set(content, key, value string, kind ValueKind) (string, error) {
	if kind == ValueText {
		value = quoteTOML(value)
	}
	lines := strings.Split(content, "\n")
	at := findTOML(lines, key)
	if _, readable := parseTOMLScalar(at.value); at.found && !readable || !at.found && at.blocked {
		return "", &ValidationError{Field: key, Message: "is written in a way the panel cannot edit; change it in the Files tab"}
	}
	table, name := splitTOMLKey(key)
	insert := at.insert
	if at.found {
		line := lines[at.line]
		start := strings.Index(line, "=") + 1
		_, rest := cutTOMLScalar(strings.TrimLeft(line[start:], " \t"))
		lines[at.line] = strings.TrimRight(line[:start], " \t") + " " + value + rest
		return strings.Join(lines, "\n"), nil
	}
	add := []string{name + " = " + value}
	if insert < 0 { // the table does not exist yet
		insert = len(lines)
		if lines[insert-1] == "" {
			insert--
		}
		add = []string{"[" + table + "]", add[0]}
		if insert > 0 {
			add = append([]string{""}, add...)
		}
	}
	out := append(append(append([]string{}, lines[:insert]...), add...), lines[insert:]...)
	if out[len(out)-1] != "" {
		out = append(out, "")
	}
	return strings.Join(out, "\n"), nil
}

func splitTOMLKey(key string) (table, name string) {
	i := strings.LastIndexByte(key, '.')
	return key[:max(i, 0)], key[i+1:]
}

// tomlPath normalizes a dotted key or table name: no spaces around the dots, no quotes.
func tomlPath(s string) string {
	parts := strings.Split(s, ".")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if n := len(p); n >= 2 && (p[0] == '"' || p[0] == '\'') && p[n-1] == p[0] {
			p = p[1 : n-1]
		}
		parts[i] = p
	}
	return strings.Join(parts, ".")
}

type tomlPosition struct {
	found  bool
	line   int
	value  string // text after "="
	insert int    // where a missing key goes: after its table's header; -1 = no such table
	// blocked: a missing key cannot be added, because its table is written in another form
	// (inline or with dotted keys) and TOML forbids defining it twice.
	blocked bool
}

// findTOML locates key, or the place where it belongs when it is not set.
func findTOML(lines []string, key string) tomlPosition {
	table, _ := splitTOMLKey(key)
	at := tomlPosition{insert: -1}
	if table == "" {
		at.insert = 0
	}
	current, quote, depth := "", "", 0
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if quote != "" { // inside a multi-line string
			if strings.Contains(line, quote) {
				quote = ""
			}
			continue
		}
		if depth > 0 { // inside a multi-line array
			depth += tomlDepth(line)
			continue
		}
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			header, _, _ := strings.Cut(line, "#")
			header = strings.TrimSpace(header)
			current = tomlPath(strings.TrimSuffix(strings.TrimPrefix(header, "["), "]"))
			if table != "" && current == table && at.insert < 0 {
				at.insert = i + 1
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		full := tomlPath(k)
		if current != "" {
			full = current + "." + full
		}
		if full == key {
			at.found, at.line, at.value = true, i, v
			return at
		}
		if strings.HasPrefix(key, full+".") || (len(current) < len(table) && strings.HasPrefix(full, table+".")) {
			at.blocked = true
		}
		for _, q := range []string{`"""`, `'''`} {
			if strings.HasPrefix(v, q) && !strings.Contains(v[3:], q) {
				quote = q
			}
		}
		if strings.HasPrefix(v, "[") || strings.HasPrefix(v, "{") {
			depth = max(tomlDepth(v), 0)
		}
	}
	return at
}

// tomlDepth counts the brackets a line opens minus those it closes, outside strings and comments.
func tomlDepth(line string) int {
	depth := 0
	for line != "" {
		switch line[0] {
		case '#':
			return depth
		case '"', '\'':
			_, line = cutTOMLScalar(line)
			continue
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		}
		line = line[1:]
	}
	return depth
}

// cutTOMLScalar splits the text after "=" into its value (quotes included) and what follows
// it, such as a comment.
func cutTOMLScalar(s string) (value, rest string) {
	end := 0
	switch {
	case strings.HasPrefix(s, `"`):
		for end = 1; end < len(s) && s[end] != '"'; end++ {
			if s[end] == '\\' {
				end++
			}
		}
		end++
	case strings.HasPrefix(s, "'"):
		end = strings.IndexByte(s[1:], '\'') + 2
	default:
		if end = strings.IndexAny(s, " \t\r#"); end < 0 {
			end = len(s)
		}
	}
	end = min(end, len(s))
	return s[:end], s[end:]
}

// parseTOMLScalar decodes a one-line string, number or boolean. Anything else is not ok.
func parseTOMLScalar(s string) (string, bool) {
	v, rest := cutTOMLScalar(s)
	if rest = strings.TrimSpace(rest); rest != "" && rest[0] != '#' {
		return "", false // e.g. a multi-line string: `""` followed by `"`
	}
	switch {
	case v == "" || v[0] == '[' || v[0] == '{':
		return "", false
	case v[0] == '\'':
		if len(v) < 2 || v[len(v)-1] != '\'' {
			return "", false
		}
		return v[1 : len(v)-1], true
	case v[0] == '"':
		return unquoteTOML(v)
	}
	return v, true
}

func unquoteTOML(v string) (string, bool) {
	if len(v) < 2 || v[len(v)-1] != '"' {
		return "", false
	}
	v = strings.ReplaceAll(v, `\e`, `\x1b`) // the only short escape Go does not share
	s, err := strconv.Unquote(v)
	return s, err == nil
}

// quoteTOML writes a basic string.
func quoteTOML(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
