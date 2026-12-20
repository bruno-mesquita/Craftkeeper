package domain

import (
	"errors"
	"testing"
	"time"
)

func TestParseTimeOfDay(t *testing.T) {
	for in, want := range map[string]int{"00:00": 0, "05:00": 300, "09:07": 547, "23:59": 1439} {
		got, err := ParseTimeOfDay(in)
		if err != nil || got != want {
			t.Errorf("ParseTimeOfDay(%q) = %d, %v; want %d", in, got, err, want)
		}
		if f := FormatTimeOfDay(want); f != in {
			t.Errorf("FormatTimeOfDay(%d) = %q, want %q", want, f, in)
		}
	}
	for _, in := range []string{"", "5:00", "24:00", "12:60", "12:5", "12-00", " 12:00", "12:00:00", "١٢:٠٠"} {
		if _, err := ParseTimeOfDay(in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ParseTimeOfDay(%q) = %v, want a validation error", in, err)
		}
	}
}

func TestLoadTimezone(t *testing.T) {
	for _, name := range []string{"America/Sao_Paulo", "UTC", "Europe/London", "America/Argentina/Buenos_Aires", "Etc/GMT+3"} {
		if _, err := LoadTimezone(name); err != nil {
			t.Errorf("LoadTimezone(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", "Local", "Mars/Olympus", "../etc/passwd", "/etc/localtime", "America/../UTC",
		"America/Sao_Paulo ", string(make([]byte, 65))} {
		if _, err := LoadTimezone(name); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("LoadTimezone(%q) = %v, want a validation error", name, err)
		}
	}
}

func TestNextDailyRun(t *testing.T) {
	sp, err := time.LoadLocation("America/Sao_Paulo") // UTC−3, no daylight saving
	if err != nil {
		t.Fatal(err)
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	utc := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		minute int
		loc    *time.Location
		after  string
		want   string
	}{
		{300, sp, "2026-12-20T07:00:00Z", "2026-12-20T08:00:00Z"}, // 04:00 local → 05:00 today
		{300, sp, "2026-12-20T08:00:00Z", "2026-12-21T08:00:00Z"}, // exactly 05:00 → strictly after
		{300, sp, "2026-12-20T12:00:00Z", "2026-12-21T08:00:00Z"}, // later in the day → tomorrow
		{1439, sp, "2026-12-31T12:00:00Z", "2027-01-01T02:59:00Z"},
		{0, sp, "2026-12-31T23:00:00Z", "2027-01-01T03:00:00Z"},
		// New York springs forward on 2026-03-08 and falls back on 2026-11-01.
		{300, ny, "2026-03-07T12:00:00Z", "2026-03-08T09:00:00Z"}, // 05:00 EDT on the day of the change
		{300, ny, "2026-11-01T12:00:00Z", "2026-11-02T10:00:00Z"}, // 05:00 EST after falling back
	} {
		if got := NextDailyRun(c.minute, c.loc, utc(c.after)); !got.Equal(utc(c.want)) || got.Location() != time.UTC {
			t.Errorf("NextDailyRun(%d, %s, %s) = %s, want %s", c.minute, c.loc, c.after, got, c.want)
		}
	}
}

func TestTellrawCommand(t *testing.T) {
	if got := TellrawCommand(`say "hi"`, "gray"); got != `tellraw @a {"color":"gray","text":"say \"hi\""}` {
		t.Fatalf("TellrawCommand = %s", got)
	}
	if err := ValidateConsoleCommand(TellrawCommand("line\nbreak", "yellow")); err != nil {
		t.Fatalf("a newline in the text must stay escaped: %v", err)
	}
}
