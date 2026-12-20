-- 0009_restart_schedules: a daily restart per server, at a time of day in the time zone of the
-- person who set it (the host runs in UTC), after a countdown in the game chat. Rows go with
-- their server. Time and zone are kept while the schedule is off.

CREATE TABLE restart_schedules (
    server_id   TEXT    PRIMARY KEY REFERENCES servers (id) ON DELETE CASCADE,
    enabled     INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    minute      INTEGER NOT NULL CHECK (minute BETWEEN 0 AND 1439), -- minutes after midnight
    timezone    TEXT    NOT NULL,                                    -- IANA name
    next_run_at INTEGER NOT NULL                                     -- Unix seconds; 0 while off
);
