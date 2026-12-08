// Package integration assembles the read-only summary other local tools (the homelab
// dashboard) read with an integration token: every server with its status, players online
// and container metrics.
package integration

import (
	"context"
	"sync"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/application/servers"
	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

type ServerLister interface {
	List(ctx context.Context) ([]servers.View, error)
}

type ContainerMetrics interface {
	Containers(ctx context.Context) (domain.ContainerSnapshot, error)
}

type PlayerCounter interface {
	Online(ctx context.Context, id string) (domain.OnlinePlayers, error)
}

// pingTimeout bounds the players lookup of each server, so one game still loading its
// world does not hold the whole summary.
const pingTimeout = 2 * time.Second

// Server is one server of the summary. Players is nil when the game is not running or does
// not answer; Container is nil when metrics are unavailable or the container is missing.
type Server struct {
	servers.View
	Players   *domain.OnlinePlayers
	Container *domain.ContainerStats
}

type Summary struct {
	CollectedAt time.Time
	// MetricsAvailable is false when container metrics could not be read (Docker unreachable).
	MetricsAvailable bool
	Servers          []Server
}

type Service struct {
	servers ServerLister
	metrics ContainerMetrics
	players PlayerCounter
	now     func() time.Time
}

func NewService(s ServerLister, m ContainerMetrics, p PlayerCounter) *Service {
	return &Service{servers: s, metrics: m, players: p, now: time.Now}
}

// Summary fails only when the server list cannot be read; metrics and players are best effort.
func (s *Service) Summary(ctx context.Context) (Summary, error) {
	list, err := s.servers.List(ctx)
	if err != nil {
		return Summary{}, err
	}
	out := Summary{CollectedAt: s.now(), Servers: make([]Server, len(list))}

	byContainer := map[string]domain.ContainerStats{}
	if snap, err := s.metrics.Containers(ctx); err == nil {
		out.MetricsAvailable = true
		for _, c := range snap.Containers {
			byContainer[c.ID] = c
		}
	}

	var wg sync.WaitGroup
	for i, v := range list {
		out.Servers[i].View = v
		if c, ok := byContainer[v.ContainerID]; ok && v.ContainerID != "" {
			out.Servers[i].Container = &c
		}
		if v.Status != domain.StatusRunning {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, pingTimeout)
			defer cancel()
			if p, err := s.players.Online(pctx, v.ID); err == nil {
				out.Servers[i].Players = &p
			}
		}()
	}
	wg.Wait()
	return out, nil
}
