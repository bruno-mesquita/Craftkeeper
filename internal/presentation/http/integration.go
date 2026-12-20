package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/application/integration"
)

// integrationServerDTO is one server of GET /integration/summary. Players and container are
// null when unknown.
type integrationServerDTO struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	Loader        string                   `json:"loader"`
	Version       string                   `json:"version"`
	LoaderVersion string                   `json:"loader_version"`
	Status        string                   `json:"status"`
	Port          int                      `json:"port"`
	MemoryMB      int                      `json:"memory_mb"`
	CPUCores      float64                  `json:"cpu_cores"`
	Crash         *crashDTO                `json:"crash"`
	Modpack       *modpackDTO              `json:"modpack"`
	Paused        bool                     `json:"paused"`
	Players       *integrationPlayersDTO   `json:"players"`
	Container     *integrationContainerDTO `json:"container"`
}

type integrationPlayersDTO struct {
	Online int `json:"online"`
	Max    int `json:"max"`
}

type integrationContainerDTO struct {
	State      string  `json:"state"`
	CPUPercent float64 `json:"cpu_percent"`
	Memory     struct {
		UsedBytes  uint64 `json:"used_bytes"`
		LimitBytes uint64 `json:"limit_bytes"`
	} `json:"memory"`
}

// requireIntegrationToken admits requests carrying the configured integration token as a
// Bearer token. With no token configured the endpoint does not exist.
func (a *API) requireIntegrationToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.integrationToken == "" {
			writeError(w, http.StatusNotFound, "not_found", "unknown API endpoint")
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(a.integrationToken)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}
		next(w, r)
	}
}

func (a *API) integrationSummary(w http.ResponseWriter, r *http.Request) {
	s, err := a.integration.Summary(r.Context())
	if err != nil {
		writeDomainError(w, a.log, err)
		return
	}
	list := make([]integrationServerDTO, 0, len(s.Servers))
	for _, x := range s.Servers {
		list = append(list, toIntegrationServerDTO(x))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"collected_at":      s.CollectedAt.UTC().Format(time.RFC3339Nano),
		"metrics_available": s.MetricsAvailable,
		"servers":           list,
	})
}

func toIntegrationServerDTO(x integration.Server) integrationServerDTO {
	d := integrationServerDTO{
		ID: x.ID, Name: x.Name, Loader: x.Loader, Version: x.Version, LoaderVersion: x.LoaderVersion,
		Status: string(x.Status), Port: x.Port, MemoryMB: x.MemoryMB, CPUCores: float64(x.CPUMillicores) / 1000,
		Crash: toCrashDTO(x.Server), Modpack: toModpackDTO(x.Modpack), Paused: x.Paused,
	}
	if x.Players != nil {
		d.Players = &integrationPlayersDTO{Online: x.Players.Online, Max: x.Players.Max}
	}
	if c := x.Container; c != nil {
		d.Container = &integrationContainerDTO{State: c.State, CPUPercent: c.CPUPercent}
		d.Container.Memory.UsedBytes, d.Container.Memory.LimitBytes = c.MemoryUsedBytes, c.MemoryLimitBytes
	}
	return d
}
