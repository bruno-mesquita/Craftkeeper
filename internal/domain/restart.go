package domain

import (
	"fmt"
	"regexp"
	"time"
	// Embedded time zone database, used when the host has none: schedules keep working.
	_ "time/tzdata"
)

// RestartSchedule restarts a running server every day at a time of day in a time zone, after
// a countdown in the game chat. A server that is not running at that time is left alone.
type RestartSchedule struct {
	ServerID string
	Enabled  bool
	// Minute is the time of day, in minutes after midnight (0–1439) in Timezone.
	Minute int
	// Timezone is an IANA time zone name, such as America/Sao_Paulo: the host runs in UTC,
	// so the zone of the person who set the schedule is stored with it.
	Timezone  string
	NextRunAt time.Time // zero when off
}

var (
	timeOfDayPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)
	timezonePattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)*$`)
)

const timezoneMaxLen = 64

// ParseTimeOfDay reads "HH:MM" (24-hour clock) into minutes after midnight.
func ParseTimeOfDay(s string) (int, error) {
	m := timeOfDayPattern.FindStringSubmatch(s)
	if m == nil {
		return 0, &ValidationError{Field: "time", Message: "must be a time of day as HH:MM (00:00 to 23:59)"}
	}
	return (int(m[1][0]-'0')*10+int(m[1][1]-'0'))*60 + int(m[2][0]-'0')*10 + int(m[2][1]-'0'), nil
}

// FormatTimeOfDay writes minutes after midnight as "HH:MM".
func FormatTimeOfDay(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// LoadTimezone resolves an IANA time zone name. "Local" is refused: it would mean the host's
// zone, which is not the user's.
func LoadTimezone(name string) (*time.Location, error) {
	invalid := &ValidationError{Field: "timezone", Message: "must be an IANA time zone name, such as America/Sao_Paulo"}
	if len(name) > timezoneMaxLen || !timezonePattern.MatchString(name) || name == "Local" {
		return nil, invalid
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, invalid
	}
	return loc, nil
}

// NextDailyRun returns the first moment strictly after t when the clock in loc shows minute
// (minutes after midnight), in UTC. On a day whose daylight saving change skips or repeats
// that time, it comes once, within an hour of it.
func NextDailyRun(minute int, loc *time.Location, t time.Time) time.Time {
	l := t.In(loc)
	for day := 0; ; day++ {
		next := time.Date(l.Year(), l.Month(), l.Day()+day, minute/60, minute%60, 0, 0, loc)
		if next.After(t) {
			return next.UTC()
		}
	}
}
