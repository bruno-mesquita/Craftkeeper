package servers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

// markPaused writes (or removes) the marker the game image leaves while the game is frozen.
func (e *env) markPaused(t *testing.T, id string, paused bool) {
	t.Helper()
	p := filepath.Join(e.dir, id, domain.PausedFile)
	var err error
	if paused {
		err = os.WriteFile(p, nil, 0o600)
	} else {
		err = os.Remove(p)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) createCount() int {
	e.rt.mu.Lock()
	defer e.rt.mu.Unlock()
	n := 0
	for _, c := range e.rt.calls {
		if c == "create" {
			n++
		}
	}
	return n
}

func TestSetAutoPauseReplacesStoppedContainer(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	v, err := e.create(ctx, validInput("Survival"), e.actor)
	if err != nil {
		t.Fatal(err)
	}
	if v.AutoPause || e.rt.specs[v.ContainerID].AutoPause {
		t.Fatal("auto-pause must be off by default")
	}

	on, err := e.svc.SetAutoPause(ctx, v.ID, true, e.actor)
	if err != nil {
		t.Fatal(err)
	}
	if !on.AutoPause || on.ContainerID == v.ContainerID || on.Status != domain.StatusStopped {
		t.Fatalf("after on = %+v", on)
	}
	spec := e.rt.specs[on.ContainerID]
	if !spec.AutoPause || spec.Port != v.Port || spec.MemoryMB != v.MemoryMB || spec.DataDir != filepath.Join(e.dir, v.ID) {
		t.Fatalf("spec = %+v", spec)
	}
	for _, want := range []string{"ENABLE_AUTOPAUSE=TRUE", "MAX_TICK_TIME=-1", "ENABLE_RCON=false"} {
		if !slices.Contains(spec.Env, want) {
			t.Errorf("env %v lacks %s", spec.Env, want)
		}
	}
	if _, ok := e.rt.containers[v.ContainerID]; ok {
		t.Fatal("the old container must be removed")
	}
	if x, _ := e.repo.ByID(ctx, v.ID); !x.AutoPause || x.ContainerID != on.ContainerID {
		t.Fatalf("stored = %+v", x)
	}

	creates := e.createCount()
	if same, err := e.svc.SetAutoPause(ctx, v.ID, true, e.actor); err != nil || same.ContainerID != on.ContainerID || e.createCount() != creates {
		t.Fatalf("unchanged value must not replace the container: %+v, %v", same, err)
	}

	off, err := e.svc.SetAutoPause(ctx, v.ID, false, e.actor)
	if err != nil {
		t.Fatal(err)
	}
	spec = e.rt.specs[off.ContainerID]
	if off.AutoPause || spec.AutoPause || slices.Contains(spec.Env, "ENABLE_AUTOPAUSE=TRUE") {
		t.Fatalf("after off = %+v, spec %+v", off, spec)
	}

	events, err := e.auditDB.List(ctx, domain.AuditFilter{ServerID: v.ID, Action: domain.AuditServerAutoPause, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Target != "Survival: off" || events[1].Target != "Survival: on" || !events[0].Success {
		t.Fatalf("audit = %+v", events)
	}
}

func TestSetAutoPauseRefusesRunningServer(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	v, err := e.create(ctx, validInput("Survival"), e.actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Start(ctx, v.ID, e.actor); err != nil {
		t.Fatal(err)
	}
	creates := e.createCount()
	if _, err := e.svc.SetAutoPause(ctx, v.ID, true, e.actor); !errors.Is(err, domain.ErrServerRunning) {
		t.Fatalf("err = %v, want ErrServerRunning", err)
	}
	if x, _ := e.repo.ByID(ctx, v.ID); x.AutoPause || x.ContainerID != v.ContainerID || e.createCount() != creates {
		t.Fatalf("a running server must be left alone: %+v", x)
	}
}

func TestSetAutoPauseUndoesFailedReplacement(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	v, err := e.create(ctx, validInput("Survival"), e.actor)
	if err != nil {
		t.Fatal(err)
	}
	e.rt.fail["create"] = errors.New("daemon refused")
	if _, err := e.svc.SetAutoPause(ctx, v.ID, true, e.actor); err == nil {
		t.Fatal("expected the failed create to surface")
	}
	x, _ := e.repo.ByID(ctx, v.ID)
	if x.AutoPause || x.ContainerID != v.ContainerID {
		t.Fatalf("stored = %+v", x)
	}
	if _, ok := e.rt.containers[v.ContainerID]; !ok {
		t.Fatal("the old container must stay")
	}
	if e.rt.calls[len(e.rt.calls)-1] != "rename-back" {
		t.Fatalf("calls = %v: the old container must get its name back", e.rt.calls)
	}
}

func TestPausedIsDerivedFromTheMarker(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	in := validInput("Survival")
	v, err := e.create(ctx, in, e.actor)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := e.create(ctx, validInput("Plain"), e.actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetAutoPause(ctx, v.ID, true, e.actor); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{v.ID, plain.ID} {
		if _, err := e.svc.Start(ctx, id, e.actor); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := e.svc.Get(ctx, v.ID); got.Paused {
		t.Fatal("no marker: not paused")
	}

	e.markPaused(t, v.ID, true)
	e.markPaused(t, plain.ID, true) // ignored: auto-pause is off for it
	got, err := e.svc.Get(ctx, v.ID)
	if err != nil || !got.Paused || got.Status != domain.StatusRunning {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	list, err := e.svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list {
		if want := x.ID == v.ID; x.Paused != want {
			t.Errorf("%s: paused = %v, want %v", x.Name, x.Paused, want)
		}
	}

	// A marker left behind by a stopped container does not make it paused.
	if _, err := e.svc.Kill(ctx, v.ID, e.actor); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Get(ctx, v.ID); got.Paused || got.Status != domain.StatusStopped {
		t.Fatalf("stopped = %+v", got)
	}
}

func TestStopWakesPausedGameFirst(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	v, err := e.create(ctx, validInput("Survival"), e.actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetAutoPause(ctx, v.ID, true, e.actor); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Start(ctx, v.ID, e.actor); err != nil {
		t.Fatal(err)
	}
	var knocked []int
	e.svc.cfg.Knock = func(_ context.Context, port int) error {
		e.rt.mu.Lock()
		e.rt.calls = append(e.rt.calls, "knock")
		e.rt.mu.Unlock()
		knocked = append(knocked, port)
		e.markPaused(t, v.ID, false) // the image resumes the game and removes the marker
		return nil
	}

	// Awake: no knock.
	if _, err := e.svc.Restart(ctx, v.ID, e.actor); err != nil {
		t.Fatal(err)
	}
	if len(knocked) != 0 {
		t.Fatalf("knocked an awake game: %v", knocked)
	}

	e.markPaused(t, v.ID, true)
	stopped, err := e.svc.Stop(ctx, v.ID, e.actor)
	if err != nil || stopped.Status != domain.StatusStopped {
		t.Fatalf("Stop = %+v, %v", stopped, err)
	}
	if !slices.Equal(knocked, []int{v.Port}) {
		t.Fatalf("knocked = %v, want [%d]", knocked, v.Port)
	}
	k, s := slices.Index(e.rt.calls, "knock"), slices.Index(e.rt.calls, "stop")
	if k < 0 || s < k {
		t.Fatalf("calls = %v: the game must be woken before the stop", e.rt.calls)
	}
}

func TestWakeGivesUpWhenTheKnockFails(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	v, err := e.create(ctx, validInput("Survival"), e.actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetAutoPause(ctx, v.ID, true, e.actor); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Start(ctx, v.ID, e.actor); err != nil {
		t.Fatal(err)
	}
	e.markPaused(t, v.ID, true)
	e.svc.cfg.Knock = func(context.Context, int) error { return errors.New("connection refused") }
	if _, err := e.svc.Stop(ctx, v.ID, e.actor); err != nil {
		t.Fatalf("a failed wake must not block the stop: %v", err)
	}
}
