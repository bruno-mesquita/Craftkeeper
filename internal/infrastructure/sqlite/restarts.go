package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

// RestartSchedules stores the daily restart of each server. Rows are removed with their
// server (ON DELETE CASCADE).
type RestartSchedules struct{ s *Store }

func NewRestartSchedules(s *Store) *RestartSchedules { return &RestartSchedules{s: s} }

const restartColumns = `server_id, enabled, minute, timezone, next_run_at`

// Schedule returns a server's restart schedule; a server without one has it off.
func (r *RestartSchedules) Schedule(ctx context.Context, serverID string) (domain.RestartSchedule, error) {
	sc, err := scanRestart(r.s.read.QueryRowContext(ctx,
		`SELECT `+restartColumns+` FROM restart_schedules WHERE server_id = ?`, serverID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RestartSchedule{ServerID: serverID}, nil
	}
	return sc, err
}

func (r *RestartSchedules) PutSchedule(ctx context.Context, sc domain.RestartSchedule) error {
	_, err := r.s.write.ExecContext(ctx, `INSERT INTO restart_schedules (`+restartColumns+`) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (server_id) DO UPDATE SET enabled = excluded.enabled, minute = excluded.minute,
			timezone = excluded.timezone, next_run_at = excluded.next_run_at`,
		sc.ServerID, sc.Enabled, sc.Minute, sc.Timezone, zeroUnix(sc.NextRunAt))
	return err
}

// DueSchedules returns the enabled schedules whose next run is at or before until, soonest
// first.
func (r *RestartSchedules) DueSchedules(ctx context.Context, until time.Time) ([]domain.RestartSchedule, error) {
	rows, err := r.s.read.QueryContext(ctx, `SELECT `+restartColumns+` FROM restart_schedules
		WHERE enabled = 1 AND next_run_at > 0 AND next_run_at <= ? ORDER BY next_run_at`, unix(until))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RestartSchedule
	for rows.Next() {
		sc, err := scanRestart(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// AdvanceNextRun moves a schedule's next run from prev to next. It changes nothing when the
// schedule was changed meanwhile (its next run is no longer prev): the new one stands.
func (r *RestartSchedules) AdvanceNextRun(ctx context.Context, serverID string, prev, next time.Time) error {
	_, err := r.s.write.ExecContext(ctx, `UPDATE restart_schedules SET next_run_at = ? WHERE server_id = ? AND next_run_at = ?`,
		unix(next), serverID, unix(prev))
	return err
}

func scanRestart(row interface{ Scan(...any) error }) (domain.RestartSchedule, error) {
	var sc domain.RestartSchedule
	var next int64
	if err := row.Scan(&sc.ServerID, &sc.Enabled, &sc.Minute, &sc.Timezone, &next); err != nil {
		return domain.RestartSchedule{}, err
	}
	if next != 0 {
		sc.NextRunAt = fromUnix(next)
	}
	return sc, nil
}
