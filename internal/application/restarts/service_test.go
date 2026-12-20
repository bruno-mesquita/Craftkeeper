package restarts

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/application/servers"
	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

const serverID = "AAAAAAAAAAAAAAAAAAAAAAAAAA"

// start is 04:54:30 in São Paulo (UTC−3); the restart is at 05:00 there, 08:00 UTC.
var (
	start     = time.Date(2026, 12, 20, 7, 54, 30, 0, time.UTC)
	restartAt = time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	tomorrow  = restartAt.Add(24 * time.Hour)
)

type env struct {
	svc  *Service
	repo *fakeRepo
	srv  *fakeServers
	hold *fakeHolder
	clk  *clock

	mu     sync.Mutex
	log    []string
	audits []domain.AuditEvent
}

func (e *env) record(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.log = append(e.log, s)
}

func (e *env) events() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.log)
}

func (e *env) Record(_ context.Context, ev domain.AuditEvent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.audits = append(e.audits, ev)
	return nil
}

func (e *env) Send(_ context.Context, id, command string) error {
	e.record("send " + command)
	return e.srv.sendErr
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{repo: &fakeRepo{rows: map[string]domain.RestartSchedule{}}, clk: &clock{t: start}}
	e.srv = &fakeServers{env: e, status: domain.StatusRunning}
	e.hold = &fakeHolder{env: e}
	e.svc = NewService(e.repo, e.srv, e, e.hold, e, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.svc.now, e.svc.wait = e.clk.now, e.clk.wait
	return e
}

// schedule stores an enabled 05:00 São Paulo schedule due at restartAt.
func (e *env) schedule() domain.RestartSchedule {
	sc := domain.RestartSchedule{ServerID: serverID, Enabled: true, Minute: 300, Timezone: "America/Sao_Paulo", NextRunAt: restartAt}
	e.repo.rows[serverID] = sc
	return sc
}

// run looks for due schedules once and waits for the countdowns it started.
func (e *env) run(ctx context.Context) {
	e.svc.runDue(ctx)
	e.svc.wg.Wait()
}

func (e *env) nextRun() time.Time {
	sc, _ := e.repo.Schedule(context.Background(), serverID)
	return sc.NextRunAt
}

func send(text string) string { return "send " + domain.TellrawCommand(text, chatColor) }

var fullCountdown = []string{"hold", send(warnings[0].text), send(warnings[1].text), send(warnings[2].text), "restart"}

// --- fakes -------------------------------------------------------------------------------

type fakeRepo struct {
	mu   sync.Mutex
	rows map[string]domain.RestartSchedule
}

func (r *fakeRepo) Schedule(_ context.Context, id string) (domain.RestartSchedule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sc, ok := r.rows[id]; ok {
		return sc, nil
	}
	return domain.RestartSchedule{ServerID: id}, nil
}

func (r *fakeRepo) PutSchedule(_ context.Context, sc domain.RestartSchedule) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[sc.ServerID] = sc
	return nil
}

func (r *fakeRepo) DueSchedules(_ context.Context, until time.Time) ([]domain.RestartSchedule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.RestartSchedule
	for _, sc := range r.rows {
		if sc.Enabled && !sc.NextRunAt.IsZero() && !sc.NextRunAt.After(until) {
			out = append(out, sc)
		}
	}
	return out, nil
}

func (r *fakeRepo) AdvanceNextRun(_ context.Context, id string, prev, next time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sc, ok := r.rows[id]; ok && sc.NextRunAt.Equal(prev) {
		sc.NextRunAt = next
		r.rows[id] = sc
	}
	return nil
}

func (r *fakeRepo) set(sc domain.RestartSchedule) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[sc.ServerID] = sc
}

type fakeServers struct {
	env     *env
	mu      sync.Mutex
	status  domain.ServerStatus
	sendErr error
	actors  []servers.Actor
}

func (s *fakeServers) set(st domain.ServerStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = st
}

func (s *fakeServers) Get(_ context.Context, id string) (servers.View, error) {
	if id != serverID {
		return servers.View{}, domain.ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return servers.View{Server: domain.Server{ID: id, Name: "Survival"}, Status: s.status}, nil
}

func (s *fakeServers) Restart(ctx context.Context, id string, actor servers.Actor) (servers.View, error) {
	if ctx.Err() != nil {
		return servers.View{}, ctx.Err()
	}
	s.env.record("restart")
	s.mu.Lock()
	s.actors = append(s.actors, actor)
	s.mu.Unlock()
	return s.Get(ctx, id)
}

type fakeHolder struct {
	env *env
	mu  sync.Mutex
	err error // returned instead of calling fn (a backup in progress)
}

func (h *fakeHolder) Hold(ctx context.Context, _ string, fn func(context.Context) error) error {
	h.mu.Lock()
	err := h.err
	h.mu.Unlock()
	if err != nil {
		return err
	}
	h.env.record("hold")
	return fn(ctx)
}

// clock is the fake time: wait advances it at once. onWait, when set, runs before each wait
// (with its index) and may block or change the world.
type clock struct {
	mu     sync.Mutex
	t      time.Time
	waits  []time.Duration
	onWait func(n int)
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) wait(ctx context.Context, d time.Duration) error {
	c.mu.Lock()
	n, hook := len(c.waits), c.onWait
	c.waits = append(c.waits, d)
	c.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if d > 0 {
		c.t = c.t.Add(d)
	}
	c.mu.Unlock()
	return nil
}

// --- tests -------------------------------------------------------------------------------

func TestUpdateSchedule(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	actor := servers.Actor{UserID: "U", IP: "127.0.0.1"}

	sc, err := e.svc.UpdateSchedule(ctx, serverID, true, 300, "America/Sao_Paulo", actor)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.RestartSchedule{ServerID: serverID, Enabled: true, Minute: 300, Timezone: "America/Sao_Paulo", NextRunAt: restartAt}
	if sc != want || e.repo.rows[serverID] != want {
		t.Fatalf("on = %+v, stored %+v; want %+v", sc, e.repo.rows[serverID], want)
	}
	// Off keeps the time and zone, with no next run.
	if sc, err = e.svc.UpdateSchedule(ctx, serverID, false, 300, "America/Sao_Paulo", actor); err != nil || sc.Enabled || !sc.NextRunAt.IsZero() ||
		sc.Minute != 300 || sc.Timezone != "America/Sao_Paulo" {
		t.Fatalf("off = %+v, %v", sc, err)
	}
	if got, _ := e.svc.Schedule(ctx, serverID); got != sc {
		t.Fatalf("Schedule = %+v", got)
	}

	if len(e.audits) != 2 || e.audits[0].Action != domain.AuditServerRestartSchedule || e.audits[0].UserID != "U" ||
		e.audits[0].ServerID != serverID || e.audits[0].Target != "Survival: 05:00 America/Sao_Paulo" ||
		e.audits[1].Target != "Survival: off" || !e.audits[1].Success {
		t.Fatalf("audit = %+v", e.audits)
	}

	for _, c := range []struct {
		minute int
		tz     string
		field  string
	}{{-1, "UTC", "time"}, {1440, "UTC", "time"}, {300, "Mars/Olympus", "timezone"}, {300, "Local", "timezone"}} {
		_, err := e.svc.UpdateSchedule(ctx, serverID, true, c.minute, c.tz, actor)
		var ve *domain.ValidationError
		if !errors.As(err, &ve) || ve.Field != c.field {
			t.Errorf("(%d, %q) = %v, want a %s validation error", c.minute, c.tz, err, c.field)
		}
	}
	if _, err := e.svc.UpdateSchedule(ctx, "BBBBBBBBBBBBBBBBBBBBBBBBBB", true, 300, "UTC", actor); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown server = %v", err)
	}
	if _, err := e.svc.Schedule(ctx, "BBBBBBBBBBBBBBBBBBBBBBBBBB"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown server = %v", err)
	}
}

func TestCountdownThenRestart(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	e.run(context.Background())

	if ev := e.events(); !slices.Equal(ev, fullCountdown) {
		t.Fatalf("events = %v", ev)
	}
	// Warnings 5 min, 1 min and 10 s before 05:00, the restart at 05:00 sharp.
	if want := []time.Duration{30 * time.Second, 4 * time.Minute, 50 * time.Second, 10 * time.Second}; !slices.Equal(e.clk.waits, want) {
		t.Fatalf("waits = %v, want %v", e.clk.waits, want)
	}
	if !e.clk.now().Equal(restartAt) {
		t.Fatalf("restarted at %s", e.clk.now())
	}
	if len(e.srv.actors) != 1 || e.srv.actors[0] != (servers.Actor{}) {
		t.Fatalf("a scheduled restart has no user: %+v", e.srv.actors)
	}
	if !e.nextRun().Equal(tomorrow) {
		t.Fatalf("next run = %s, want %s", e.nextRun(), tomorrow)
	}
	if len(e.svc.active) != 0 {
		t.Fatalf("countdown still marked active: %v", e.svc.active)
	}
}

func TestNotDueYet(t *testing.T) {
	e := newEnv(t)
	sc := e.schedule()
	sc.NextRunAt = start.Add(warnings[0].before + tick + time.Second)
	e.repo.set(sc)
	e.run(context.Background())
	if ev := e.events(); len(ev) != 0 {
		t.Fatalf("events = %v", ev)
	}
}

func TestLateStartGetsFullCountdown(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	e.clk.t = restartAt.Add(2 * time.Minute) // the panel was down at 05:00
	e.run(context.Background())
	if ev := e.events(); !slices.Equal(ev, fullCountdown) {
		t.Fatalf("events = %v", ev)
	}
	if want := restartAt.Add(7 * time.Minute); !e.clk.now().Equal(want) {
		t.Fatalf("restarted at %s, want %s", e.clk.now(), want)
	}
	if !e.nextRun().Equal(tomorrow) {
		t.Fatalf("next run = %s", e.nextRun())
	}
}

func TestMissedRestartWaitsForTomorrow(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	e.clk.t = restartAt.Add(missedAfter + time.Second)
	e.run(context.Background())
	if ev := e.events(); len(ev) != 0 {
		t.Fatalf("events = %v", ev)
	}
	if !e.nextRun().Equal(tomorrow) {
		t.Fatalf("next run = %s", e.nextRun())
	}
}

func TestServerNotRunningIsLeftAlone(t *testing.T) {
	for _, st := range []domain.ServerStatus{domain.StatusStopped, domain.StatusCrashed, domain.StatusStarting, domain.StatusUnknown} {
		e := newEnv(t)
		e.schedule()
		e.srv.set(st)
		e.run(context.Background())
		if ev := e.events(); !slices.Equal(ev, []string{"hold"}) {
			t.Errorf("%s: events = %v", st, ev)
		}
		if !e.nextRun().Equal(tomorrow) {
			t.Errorf("%s: next run = %s", st, e.nextRun())
		}
	}
}

func TestStoppedDuringCountdown(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	e.clk.onWait = func(n int) {
		if n == 1 { // after the first warning
			e.srv.set(domain.StatusStopped)
		}
	}
	e.run(context.Background())
	if ev := e.events(); !slices.Equal(ev, []string{"hold", send(warnings[0].text)}) {
		t.Fatalf("events = %v", ev)
	}
	if !e.nextRun().Equal(tomorrow) {
		t.Fatalf("next run = %s", e.nextRun())
	}
}

func TestScheduleChangeCancelsCountdown(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	off := domain.RestartSchedule{ServerID: serverID, Minute: 300, Timezone: "America/Sao_Paulo"}
	e.clk.onWait = func(n int) {
		if n == 2 {
			e.repo.set(off)
		}
	}
	e.run(context.Background())
	if ev := e.events(); !slices.Equal(ev, fullCountdown[:3]) {
		t.Fatalf("events = %v", ev)
	}
	if sc, _ := e.repo.Schedule(context.Background(), serverID); sc != off {
		t.Fatalf("the new schedule must stand: %+v", sc)
	}
}

func TestBackupInProgressRetries(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	e.hold.err = domain.ErrBackupInProgress
	e.run(context.Background())
	if ev := e.events(); len(ev) != 0 || !e.nextRun().Equal(restartAt) {
		t.Fatalf("events = %v, next run = %s", ev, e.nextRun())
	}

	// The backup ends; the next tick restarts the server.
	e.hold.mu.Lock()
	e.hold.err = nil
	e.hold.mu.Unlock()
	e.clk.t = e.clk.t.Add(tick)
	e.run(context.Background())
	if ev := e.events(); !slices.Equal(ev, fullCountdown) || !e.nextRun().Equal(tomorrow) {
		t.Fatalf("events = %v, next run = %s", ev, e.nextRun())
	}
}

func TestWarningFailureDoesNotPreventRestart(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	e.srv.sendErr = errors.New("console closed")
	e.run(context.Background())
	if ev := e.events(); !slices.Equal(ev, fullCountdown) {
		t.Fatalf("events = %v", ev)
	}
}

func TestShutdownDuringCountdown(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	ctx, cancel := context.WithCancel(context.Background())
	e.clk.onWait = func(n int) {
		if n == 2 {
			cancel()
		}
	}
	e.run(ctx)
	if ev := e.events(); !slices.Equal(ev, fullCountdown[:3]) {
		t.Fatalf("events = %v", ev)
	}
	// Still due: the next start counts down again.
	if !e.nextRun().Equal(restartAt) {
		t.Fatalf("next run = %s", e.nextRun())
	}
}

func TestOneCountdownPerServer(t *testing.T) {
	e := newEnv(t)
	e.schedule()
	waiting, release := make(chan struct{}), make(chan struct{})
	e.clk.onWait = func(n int) {
		if n == 0 {
			close(waiting)
			<-release
		}
	}
	e.svc.runDue(context.Background())
	<-waiting
	e.svc.runDue(context.Background()) // a tick during the countdown
	close(release)
	e.svc.wg.Wait()
	if ev := e.events(); !slices.Equal(ev, fullCountdown) {
		t.Fatalf("events = %v", ev)
	}
}

func TestRunStopsWithContext(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		e.svc.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
}
