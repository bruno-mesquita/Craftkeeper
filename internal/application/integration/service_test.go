package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/bruno-mesquita/Craftkeeper/internal/application/servers"
	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

type fakeServers struct {
	list []servers.View
	err  error
}

func (f fakeServers) List(context.Context) ([]servers.View, error) { return f.list, f.err }

type fakeMetrics struct {
	snap domain.ContainerSnapshot
	err  error
}

func (f fakeMetrics) Containers(context.Context) (domain.ContainerSnapshot, error) {
	return f.snap, f.err
}

type fakePlayers map[string]domain.OnlinePlayers

func (f fakePlayers) Online(_ context.Context, id string) (domain.OnlinePlayers, error) {
	p, ok := f[id]
	if !ok {
		return domain.OnlinePlayers{}, domain.ErrGameUnreachable
	}
	return p, nil
}

func view(id, container string, st domain.ServerStatus) servers.View {
	v := servers.View{Status: st}
	v.ID, v.ContainerID = id, container
	return v
}

func TestSummary(t *testing.T) {
	list := []servers.View{
		view("A", "c1", domain.StatusRunning),
		view("B", "c2", domain.StatusRunning), // game not answering
		view("C", "c3", domain.StatusStopped),
		view("D", "", domain.StatusCreating),
	}
	metrics := fakeMetrics{snap: domain.ContainerSnapshot{Containers: []domain.ContainerStats{
		{ID: "c1", CPUPercent: 50}, {ID: "c3", State: "exited"},
	}}}
	players := fakePlayers{"A": {Online: 2, Max: 20}, "C": {Online: 9}}

	got, err := NewService(fakeServers{list: list}, metrics, players).Summary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.MetricsAvailable || len(got.Servers) != 4 {
		t.Fatalf("summary = %+v", got)
	}
	a, b, c, d := got.Servers[0], got.Servers[1], got.Servers[2], got.Servers[3]
	if a.Players == nil || a.Players.Online != 2 || a.Container == nil || a.Container.CPUPercent != 50 {
		t.Fatalf("A = %+v", a)
	}
	if b.Players != nil || b.Container != nil {
		t.Fatalf("B = %+v", b)
	}
	if c.Players != nil || c.Container == nil { // stopped: no ping even if the game would answer
		t.Fatalf("C = %+v", c)
	}
	if d.Players != nil || d.Container != nil {
		t.Fatalf("D = %+v", d)
	}
}

func TestSummaryDegrades(t *testing.T) {
	list := []servers.View{view("A", "c1", domain.StatusRunning)}
	got, err := NewService(fakeServers{list: list}, fakeMetrics{err: domain.ErrDockerUnavailable}, fakePlayers{}).
		Summary(context.Background())
	if err != nil || got.MetricsAvailable || got.Servers[0].Container != nil {
		t.Fatalf("summary = %+v, err = %v", got, err)
	}

	boom := errors.New("db down")
	if _, err := NewService(fakeServers{err: boom}, fakeMetrics{}, fakePlayers{}).Summary(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
