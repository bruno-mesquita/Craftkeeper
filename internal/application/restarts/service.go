// Package restarts implements the daily restart of a server: at a time of day in the user's
// time zone, a running server is warned in the game chat and then restarted, which gives the
// game back the memory it accumulated.
package restarts

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/application/servers"
	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

// Repository stores the schedules (sqlite.RestartSchedules).
type Repository interface {
	Schedule(ctx context.Context, serverID string) (domain.RestartSchedule, error)
	PutSchedule(ctx context.Context, sc domain.RestartSchedule) error
	DueSchedules(ctx context.Context, until time.Time) ([]domain.RestartSchedule, error)
	AdvanceNextRun(ctx context.Context, serverID string, prev, next time.Time) error
}

// Servers resolves and restarts servers (servers.Service).
type Servers interface {
	Get(ctx context.Context, id string) (servers.View, error)
	Restart(ctx context.Context, id string, actor servers.Actor) (servers.View, error)
}

// Console sends the warnings to the game chat (console.Service).
type Console interface {
	Send(ctx context.Context, serverID, command string) error
}

// Holder keeps backups and restores away from a server during fn (backups.Service).
type Holder interface {
	Hold(ctx context.Context, serverID string, fn func(ctx context.Context) error) error
}

type AuditRecorder interface {
	Record(ctx context.Context, e domain.AuditEvent) error
}

const (
	// tick is how often due schedules are looked for.
	tick = time.Minute
	// missedAfter: a restart not begun this long after its time (the panel was down, or a
	// backup kept the server busy) is skipped until the next day rather than run at an
	// unexpected hour.
	missedAfter = 30 * time.Minute
	chatColor   = "yellow"
)

// warnings are the chat messages before a restart, by how long before it they are sent. The
// first one is the countdown's length.
var warnings = []struct {
	before time.Duration
	text   string
}{
	{5 * time.Minute, "[Restart] The server restarts in 5 minutes."},
	{time.Minute, "[Restart] The server restarts in 1 minute."},
	{10 * time.Second, "[Restart] The server restarts in 10 seconds."},
}

type Service struct {
	repo    Repository
	servers Servers
	console Console
	holder  Holder
	audit   AuditRecorder
	log     *slog.Logger
	now     func() time.Time
	// wait sleeps for d, or until ctx ends (then it returns ctx's error).
	wait func(ctx context.Context, d time.Duration) error

	mu     sync.Mutex
	active map[string]bool // servers counting down
	wg     sync.WaitGroup  // countdowns
}

func NewService(repo Repository, srv Servers, con Console, holder Holder, audit AuditRecorder, log *slog.Logger) *Service {
	return &Service{repo: repo, servers: srv, console: con, holder: holder, audit: audit, log: log,
		now: time.Now, wait: wait, active: map[string]bool{}}
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Service) Schedule(ctx context.Context, serverID string) (domain.RestartSchedule, error) {
	if _, err := s.servers.Get(ctx, serverID); err != nil {
		return domain.RestartSchedule{}, err
	}
	return s.repo.Schedule(ctx, serverID)
}

// UpdateSchedule sets a server's daily restart: on or off, at minute (minutes after midnight)
// in timezone (IANA name). Time and zone are kept while off. Changing the schedule cancels a
// countdown in progress.
func (s *Service) UpdateSchedule(ctx context.Context, serverID string, enabled bool, minute int, timezone string,
	actor servers.Actor) (domain.RestartSchedule, error) {
	if minute < 0 || minute >= 24*60 {
		return domain.RestartSchedule{}, &domain.ValidationError{Field: "time", Message: "must be a time of day as HH:MM (00:00 to 23:59)"}
	}
	loc, err := domain.LoadTimezone(timezone)
	if err != nil {
		return domain.RestartSchedule{}, err
	}
	view, err := s.servers.Get(ctx, serverID)
	if err != nil {
		return domain.RestartSchedule{}, err
	}
	sc := domain.RestartSchedule{ServerID: serverID, Enabled: enabled, Minute: minute, Timezone: timezone}
	target := view.Name + ": off"
	if enabled {
		sc.NextRunAt = domain.NextDailyRun(minute, loc, s.now().UTC().Truncate(time.Second))
		target = view.Name + ": " + domain.FormatTimeOfDay(minute) + " " + timezone
	}
	err = s.repo.PutSchedule(ctx, sc)
	s.record(ctx, actor, view.ID, target, err == nil)
	if err != nil {
		return domain.RestartSchedule{}, err
	}
	return sc, nil
}

// Run starts the countdown of due restarts every tick until ctx is cancelled, then waits for
// the countdowns, which end without restarting (a restart already asked of Docker finishes).
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	defer s.wg.Wait()
	for {
		s.runDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// runDue starts the countdown of every schedule whose restart comes within a countdown and a
// tick from now, so the first warning is never late. A server already counting down is left
// to its countdown.
func (s *Service) runDue(ctx context.Context) {
	now := s.now().UTC()
	due, err := s.repo.DueSchedules(ctx, now.Add(warnings[0].before+tick))
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("restart schedules not read", "err", err)
		}
		return
	}
	for _, sc := range due {
		s.mu.Lock()
		counting := s.active[sc.ServerID]
		start := !counting && !now.After(sc.NextRunAt.Add(missedAfter))
		if start {
			s.active[sc.ServerID] = true
		}
		s.mu.Unlock()
		switch {
		case start:
			s.wg.Add(1)
			go s.restart(ctx, sc)
		case !counting:
			s.log.Warn("scheduled restart missed; next one tomorrow", "server_id", sc.ServerID, "at", sc.NextRunAt)
			s.advance(ctx, sc)
		}
	}
}

// errSkipped: the server was not running, or the schedule changed; no restart today.
var errSkipped = errors.New("restarts: skipped")

// restart counts down and restarts one server, holding it so no backup starts meanwhile, then
// plans the next day's restart. A backup in progress, or the panel shutting down, leaves the
// schedule due: it is tried again on the next tick (or the next start), until missedAfter.
func (s *Service) restart(ctx context.Context, sc domain.RestartSchedule) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		delete(s.active, sc.ServerID)
		s.mu.Unlock()
	}()
	err := s.holder.Hold(ctx, sc.ServerID, func(ctx context.Context) error { return s.countdown(ctx, sc) })
	switch {
	case ctx.Err() != nil && !errors.Is(err, errRestarted):
		return
	case errors.Is(err, domain.ErrBackupInProgress):
		s.log.Debug("scheduled restart waits for a backup", "server_id", sc.ServerID)
		return
	case errors.Is(err, errRestarted), errors.Is(err, errSkipped):
	case errors.Is(err, domain.ErrNotFound):
		return // server deleted; its schedule went with it
	default:
		s.log.Warn("scheduled restart failed", "server_id", sc.ServerID, "err", err)
	}
	s.advance(context.WithoutCancel(ctx), sc)
}

// errRestarted: the restart was asked of Docker (it may itself have failed, see the audit).
var errRestarted = errors.New("restarts: restarted")

// countdown warns the players, then restarts the server at the schedule's time (or a full
// countdown from now, when it starts late). It stops without restarting when the server is
// not running or the schedule changed.
func (s *Service) countdown(ctx context.Context, sc domain.RestartSchedule) error {
	at := sc.NextRunAt
	if start := s.now().Add(warnings[0].before); start.After(at) {
		at = start
	}
	for _, w := range warnings {
		if err := s.wait(ctx, at.Add(-w.before).Sub(s.now())); err != nil {
			return err
		}
		if err := s.check(ctx, sc); err != nil {
			return err
		}
		// A warning is a courtesy: failing to send one never prevents the restart.
		if err := s.console.Send(ctx, sc.ServerID, domain.TellrawCommand(w.text, chatColor)); err != nil {
			s.log.Debug("restart warning not sent", "server_id", sc.ServerID, "err", err)
		}
	}
	if err := s.wait(ctx, at.Sub(s.now())); err != nil {
		return err
	}
	if err := s.check(ctx, sc); err != nil {
		return err
	}
	// Once asked, the restart completes even if the panel is shutting down: cut short, Docker
	// could leave the game stopped. Restart records it in the audit log, without a user.
	if _, err := s.servers.Restart(context.WithoutCancel(ctx), sc.ServerID, servers.Actor{}); err != nil {
		s.log.Warn("scheduled restart failed", "server_id", sc.ServerID, "err", err)
	} else {
		s.log.Info("server restarted on schedule", "server_id", sc.ServerID)
	}
	return errRestarted
}

// check makes sure the restart still applies: the schedule is unchanged and the server runs.
func (s *Service) check(ctx context.Context, sc domain.RestartSchedule) error {
	cur, err := s.repo.Schedule(ctx, sc.ServerID)
	if err != nil {
		return err
	}
	if !cur.Enabled || !cur.NextRunAt.Equal(sc.NextRunAt) {
		return errSkipped
	}
	view, err := s.servers.Get(ctx, sc.ServerID)
	if err != nil {
		return err
	}
	if view.Status != domain.StatusRunning {
		s.log.Info("scheduled restart skipped: the server is not running", "server_id", sc.ServerID, "status", view.Status)
		return errSkipped
	}
	return nil
}

// advance plans the next day's restart, unless the schedule changed meanwhile.
func (s *Service) advance(ctx context.Context, sc domain.RestartSchedule) {
	loc, err := domain.LoadTimezone(sc.Timezone)
	if err != nil {
		s.log.Error("restart schedule has an invalid time zone", "server_id", sc.ServerID, "timezone", sc.Timezone)
		return
	}
	from := s.now().UTC()
	if sc.NextRunAt.After(from) {
		from = sc.NextRunAt
	}
	next := domain.NextDailyRun(sc.Minute, loc, from)
	if err := s.repo.AdvanceNextRun(ctx, sc.ServerID, sc.NextRunAt, next); err != nil {
		s.log.Error("next scheduled restart not stored", "server_id", sc.ServerID, "err", err)
	}
}

func (s *Service) record(ctx context.Context, actor servers.Actor, serverID, target string, success bool) {
	_ = s.audit.Record(context.WithoutCancel(ctx), domain.AuditEvent{
		CreatedAt: s.now().UTC(), UserID: actor.UserID, ServerID: serverID, Action: domain.AuditServerRestartSchedule,
		Target: target, IP: actor.IP, Success: success,
	})
}
