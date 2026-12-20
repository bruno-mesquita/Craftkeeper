package httpapi

import (
	"net/http"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

// restartScheduleDTO: time and timezone are null for a server whose schedule was never set.
type restartScheduleDTO struct {
	Enabled   bool    `json:"enabled"`
	Time      *string `json:"time"`
	Timezone  *string `json:"timezone"`
	NextRunAt *string `json:"next_run_at"`
}

func toRestartScheduleDTO(sc domain.RestartSchedule) restartScheduleDTO {
	d := restartScheduleDTO{Enabled: sc.Enabled}
	if sc.Timezone != "" {
		t, tz := domain.FormatTimeOfDay(sc.Minute), sc.Timezone
		d.Time, d.Timezone = &t, &tz
	}
	if !sc.NextRunAt.IsZero() {
		n := rfc3339(sc.NextRunAt)
		d.NextRunAt = &n
	}
	return d
}

func (a *API) getRestartSchedule(w http.ResponseWriter, r *http.Request) {
	sc, err := a.restarts.Schedule(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, a.log, err)
		return
	}
	writeJSON(w, http.StatusOK, toRestartScheduleDTO(sc))
}

func (a *API) updateRestartSchedule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled  *bool   `json:"enabled"`
		Time     *string `json:"time"`
		Timezone *string `json:"timezone"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	switch {
	case req.Enabled == nil:
		writeDomainError(w, a.log, &domain.ValidationError{Field: "enabled", Message: "is required"})
		return
	case req.Time == nil:
		writeDomainError(w, a.log, &domain.ValidationError{Field: "time", Message: "is required"})
		return
	case req.Timezone == nil:
		writeDomainError(w, a.log, &domain.ValidationError{Field: "timezone", Message: "is required"})
		return
	}
	minute, err := domain.ParseTimeOfDay(*req.Time)
	if err != nil {
		writeDomainError(w, a.log, err)
		return
	}
	sc, err := a.restarts.UpdateSchedule(r.Context(), r.PathValue("id"), *req.Enabled, minute, *req.Timezone, actorOf(r))
	if err != nil {
		writeDomainError(w, a.log, err)
		return
	}
	writeJSON(w, http.StatusOK, toRestartScheduleDTO(sc))
}
