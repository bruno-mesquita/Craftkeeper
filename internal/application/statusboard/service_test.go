package statusboard

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/application/integration"
	"github.com/bruno-mesquita/Craftkeeper/internal/application/servers"
	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

type fakeSummary struct {
	sum integration.Summary
	err error
}

func (f fakeSummary) Summary(context.Context) (integration.Summary, error) { return f.sum, f.err }

type fakePublisher struct {
	messages map[string]domain.StatusBoard
	next     int
	err      error
	calls    []string
}

func (f *fakePublisher) Create(_ context.Context, b domain.StatusBoard) (string, error) {
	f.calls = append(f.calls, "create")
	if f.err != nil {
		return "", f.err
	}
	f.next++
	id := string(rune('0' + f.next))
	f.messages[id] = b
	return id, nil
}

func (f *fakePublisher) Edit(_ context.Context, id string, b domain.StatusBoard) error {
	f.calls = append(f.calls, "edit "+id)
	if f.err != nil {
		return f.err
	}
	if _, ok := f.messages[id]; !ok {
		return domain.ErrNotFound
	}
	f.messages[id] = b
	return nil
}

type fakeSettings struct {
	host, message string
	setErr        error
}

func (f *fakeSettings) PublicHost(context.Context) (string, error)         { return f.host, nil }
func (f *fakeSettings) StatusBoardMessage(context.Context) (string, error) { return f.message, nil }
func (f *fakeSettings) SetStatusBoardMessage(_ context.Context, id string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.message = id
	return nil
}

func server(name string, port int, st domain.ServerStatus, players *domain.OnlinePlayers) integration.Server {
	v := servers.View{Status: st}
	v.Name, v.Port, v.Loader, v.Version = name, port, domain.LoaderFabric, "1.21.1"
	return integration.Server{View: v, Players: players}
}

var collected = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func newService(sum fakeSummary, p *fakePublisher, st *fakeSettings) *Service {
	return NewService(sum, p, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestBoard(t *testing.T) {
	modpack := server("Pack", 25603, domain.StatusStopped, nil)
	modpack.Modpack = domain.ModpackRef{Source: domain.ModpackSourceModrinth, Name: "Cobblemon", VersionName: "1.6"}
	vanilla := server("Vanilla", 25565, domain.StatusCrashed, nil)
	vanilla.Loader, vanilla.Version = domain.LoaderVanilla, domain.MinecraftLatest
	asleep := server("Asleep", 25606, domain.StatusRunning, &domain.OnlinePlayers{Online: 0, Max: 10})
	asleep.Paused = true // auto-pause froze the game
	sum := fakeSummary{sum: integration.Summary{CollectedAt: collected, Servers: []integration.Server{
		server("Survival", 25601, domain.StatusRunning, &domain.OnlinePlayers{Online: 2, Max: 20}),
		server("Loading", 25602, domain.StatusRunning, nil), // game not answering yet
		modpack,
		vanilla,
		server("New", 25604, domain.StatusCreating, nil),
		server("Broken", 25605, domain.StatusCreateFailed, nil),
		asleep,
	}}}
	p := &fakePublisher{messages: map[string]domain.StatusBoard{}}
	if err := newService(sum, p, &fakeSettings{host: "mc.example.com"}).update(context.Background()); err != nil {
		t.Fatal(err)
	}

	want := domain.StatusBoard{UpdatedAt: collected, Servers: []domain.BoardServer{
		{Name: "Survival", Game: "Fabric 1.21.1", Address: "mc.example.com:25601", State: domain.BoardOnline,
			Players: &domain.OnlinePlayers{Online: 2, Max: 20}},
		{Name: "Loading", Game: "Fabric 1.21.1", Address: "mc.example.com:25602", State: domain.BoardStarting},
		{Name: "Pack", Game: "Cobblemon 1.6", Address: "mc.example.com:25603", State: domain.BoardOffline},
		{Name: "Vanilla", Game: "Vanilla (latest)", Address: "mc.example.com", State: domain.BoardOffline},
		{Name: "Asleep", Game: "Fabric 1.21.1", Address: "mc.example.com:25606", State: domain.BoardAsleep},
	}}
	if got := p.messages["1"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("board =\n%+v\nwant\n%+v", got, want)
	}
}

func TestBoardWithoutPublicHost(t *testing.T) {
	sum := fakeSummary{sum: integration.Summary{Servers: []integration.Server{server("A", 25601, domain.StatusStopped, nil)}}}
	p := &fakePublisher{messages: map[string]domain.StatusBoard{}}
	if err := newService(sum, p, &fakeSettings{}).update(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a := p.messages["1"].Servers[0].Address; a != "" {
		t.Fatalf("address = %q, want none", a)
	}
}

func TestUpdateEditsTheSameMessage(t *testing.T) {
	ctx := context.Background()
	p := &fakePublisher{messages: map[string]domain.StatusBoard{"7": {}}}
	st := &fakeSettings{message: "7"} // stored by a previous run
	s := newService(fakeSummary{}, p, st)

	for range 2 {
		if err := s.update(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"edit 7", "edit 7"}; !reflect.DeepEqual(p.calls, want) {
		t.Fatalf("calls = %v, want %v", p.calls, want)
	}

	// Deleted in the channel: post a new message, store it, then edit that one.
	delete(p.messages, "7")
	for range 2 {
		if err := s.update(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"edit 7", "edit 7", "edit 7", "create", "edit 1"}; !reflect.DeepEqual(p.calls, want) {
		t.Fatalf("calls = %v, want %v", p.calls, want)
	}
	if st.message != "1" {
		t.Fatalf("stored message = %q", st.message)
	}
}

func TestUpdateFailures(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")

	// No summary: nothing is published.
	p := &fakePublisher{messages: map[string]domain.StatusBoard{}}
	if err := newService(fakeSummary{err: boom}, p, &fakeSettings{}).update(ctx); !errors.Is(err, boom) || len(p.calls) != 0 {
		t.Fatalf("err = %v, calls = %v", err, p.calls)
	}

	// Discord fails: the error is returned and nothing is stored.
	p = &fakePublisher{messages: map[string]domain.StatusBoard{}, err: domain.ErrRateLimited}
	st := &fakeSettings{}
	if err := newService(fakeSummary{}, p, st).update(ctx); !errors.Is(err, domain.ErrRateLimited) || st.message != "" {
		t.Fatalf("err = %v, stored = %q", err, st.message)
	}

	// Storing the ID fails: the next update still edits the message instead of reposting.
	p = &fakePublisher{messages: map[string]domain.StatusBoard{}}
	s := newService(fakeSummary{}, p, &fakeSettings{setErr: boom})
	if err := s.update(ctx); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	_ = s.update(ctx)
	if want := []string{"create", "edit 1"}; !reflect.DeepEqual(p.calls, want) {
		t.Fatalf("calls = %v, want %v", p.calls, want)
	}
}
