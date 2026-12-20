package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
	"github.com/bruno-mesquita/Craftkeeper/migrations"
)

func TestRestartSchedules(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"), migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	servers, r := NewServers(s), NewRestartSchedules(s)

	now := time.Unix(1_800_000_000, 0).UTC()
	srv := domain.Server{ID: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Name: "Survival", Game: domain.GameMinecraft, Loader: domain.LoaderVanilla,
		Version: "LATEST", MemoryMB: 2048, CPUMillicores: 2000, Port: 25601, CreatedAt: now, UpdatedAt: now}
	other := srv
	other.ID, other.Name, other.Port = "BBBBBBBBBBBBBBBBBBBBBBBBBB", "Creative", 25602
	for _, x := range []domain.Server{srv, other} {
		if err := servers.Create(ctx, x); err != nil {
			t.Fatal(err)
		}
	}

	// A server without a schedule has it off.
	if sc, err := r.Schedule(ctx, srv.ID); err != nil || sc != (domain.RestartSchedule{ServerID: srv.ID}) {
		t.Fatalf("default = %+v, %v", sc, err)
	}

	on := domain.RestartSchedule{ServerID: srv.ID, Enabled: true, Minute: 300, Timezone: "America/Sao_Paulo",
		NextRunAt: now.Add(time.Hour)}
	if err := r.PutSchedule(ctx, on); err != nil {
		t.Fatal(err)
	}
	if sc, err := r.Schedule(ctx, srv.ID); err != nil || sc != on {
		t.Fatalf("round trip = %+v, %v; want %+v", sc, err, on)
	}
	off := domain.RestartSchedule{ServerID: other.ID, Minute: 90, Timezone: "UTC"}
	if err := r.PutSchedule(ctx, off); err != nil {
		t.Fatal(err)
	}
	if sc, err := r.Schedule(ctx, other.ID); err != nil || sc != off {
		t.Fatalf("off keeps time and zone = %+v, %v", sc, err)
	}

	// Due: enabled with a next run at or before the bound; off schedules never are.
	if due, err := r.DueSchedules(ctx, now.Add(59*time.Minute)); err != nil || len(due) != 0 {
		t.Fatalf("not yet due = %+v, %v", due, err)
	}
	if due, err := r.DueSchedules(ctx, now.Add(time.Hour)); err != nil || len(due) != 1 || due[0] != on {
		t.Fatalf("due = %+v, %v", due, err)
	}

	// Advancing from a stale next run changes nothing; from the current one it moves it.
	if err := r.AdvanceNextRun(ctx, srv.ID, now, now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if sc, _ := r.Schedule(ctx, srv.ID); !sc.NextRunAt.Equal(on.NextRunAt) {
		t.Fatalf("stale advance moved the next run to %s", sc.NextRunAt)
	}
	if err := r.AdvanceNextRun(ctx, srv.ID, on.NextRunAt, now.Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if sc, _ := r.Schedule(ctx, srv.ID); !sc.NextRunAt.Equal(now.Add(25 * time.Hour)) {
		t.Fatalf("advanced next run = %s", sc.NextRunAt)
	}

	// The schedule goes with its server.
	if err := servers.Delete(ctx, srv.ID); err != nil {
		t.Fatal(err)
	}
	if sc, err := r.Schedule(ctx, srv.ID); err != nil || sc.Enabled {
		t.Fatalf("schedule of a deleted server = %+v, %v", sc, err)
	}
}
