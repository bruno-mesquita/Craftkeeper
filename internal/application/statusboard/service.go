// Package statusboard keeps one message in a chat channel (a Discord webhook) up to date with
// every server, its players and the address to join, for players without panel access.
// The message is edited in place; a new one is posted only when it is gone.
package statusboard

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/application/integration"
	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

type Summarizer interface {
	Summary(ctx context.Context) (integration.Summary, error)
}

// Publisher posts and edits the board message.
type Publisher interface {
	Create(ctx context.Context, b domain.StatusBoard) (messageID string, err error)
	// Edit fails with domain.ErrNotFound when the message no longer exists.
	Edit(ctx context.Context, messageID string, b domain.StatusBoard) error
}

type Settings interface {
	PublicHost(ctx context.Context) (string, error)
	StatusBoardMessage(ctx context.Context) (string, error)
	SetStatusBoardMessage(ctx context.Context, id string) error
}

// Interval between updates: player counts stay fresh, well under the webhook rate limits.
const Interval = time.Minute

type Service struct {
	summary   Summarizer
	publisher Publisher
	settings  Settings
	log       *slog.Logger

	// Owned by the Run goroutine.
	messageID string
	loaded    bool
	failing   bool
}

func NewService(s Summarizer, p Publisher, st Settings, log *slog.Logger) *Service {
	return &Service{summary: s, publisher: p, settings: st, log: log}
}

// Run updates the board now and then every Interval until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		err := s.update(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil && !s.failing:
			s.failing = true
			s.log.Warn("status board: update failed; retrying every minute", "err", err)
		case err == nil && s.failing:
			s.failing = false
			s.log.Info("status board: updates recovered")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) update(ctx context.Context) error {
	if !s.loaded {
		id, err := s.settings.StatusBoardMessage(ctx)
		if err != nil {
			return err
		}
		s.messageID, s.loaded = id, true
	}
	board, err := s.board(ctx)
	if err != nil {
		return err
	}
	if s.messageID != "" {
		err := s.publisher.Edit(ctx, s.messageID, board)
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		// Deleted in the channel, or posted through another webhook: post a new one.
	}
	id, err := s.publisher.Create(ctx, board)
	if err != nil {
		return err
	}
	// Kept in memory even if storing fails, so the next update edits instead of reposting.
	s.messageID = id
	return s.settings.SetStatusBoardMessage(ctx, id)
}

func (s *Service) board(ctx context.Context) (domain.StatusBoard, error) {
	sum, err := s.summary.Summary(ctx)
	if err != nil {
		return domain.StatusBoard{}, err
	}
	host, err := s.settings.PublicHost(ctx)
	if err != nil {
		return domain.StatusBoard{}, err
	}
	b := domain.StatusBoard{UpdatedAt: sum.CollectedAt, Servers: []domain.BoardServer{}}
	for _, v := range sum.Servers {
		if v.Status == domain.StatusCreating || v.Status == domain.StatusCreateFailed {
			continue // nothing to join yet
		}
		bs := domain.BoardServer{
			Name:    v.Name,
			Game:    gameLabel(v.Server),
			Address: domain.ConnectionAddress(host, v.Port),
			State:   state(v),
		}
		if bs.State == domain.BoardOnline {
			bs.Players = v.Players
		}
		b.Servers = append(b.Servers, bs)
	}
	return b, nil
}

func state(v integration.Server) domain.BoardState {
	switch {
	case v.Paused:
		return domain.BoardAsleep
	case v.Status == domain.StatusRunning && v.Players != nil:
		return domain.BoardOnline
	case v.Status == domain.StatusRunning, v.Status == domain.StatusStarting, v.Status == domain.StatusRestarting:
		return domain.BoardStarting
	default:
		return domain.BoardOffline
	}
}

var loaderNames = map[string]string{
	domain.LoaderVanilla:  "Vanilla",
	domain.LoaderFabric:   "Fabric",
	domain.LoaderForge:    "Forge",
	domain.LoaderNeoForge: "NeoForge",
}

// gameLabel tells players what to install: the modpack, or the loader and Minecraft version.
func gameLabel(sv domain.Server) string {
	if sv.Modpack.Set() {
		return strings.TrimSpace(sv.Modpack.Name + " " + sv.Modpack.VersionName)
	}
	loader := loaderNames[sv.Loader]
	if loader == "" {
		loader = sv.Loader
	}
	if sv.Version == domain.MinecraftLatest {
		return loader + " (latest)"
	}
	return loader + " " + sv.Version
}
