-- A schedule row now carries an action (restart, stop or start) so an app can
-- have office hours: one stop row and one start row beside the restart row.
CREATE TABLE app_restart_schedule_v2 (
  app_name TEXT NOT NULL,
  action TEXT NOT NULL DEFAULT 'restart',
  schedule TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT 'UTC',
  incarnation TEXT NOT NULL DEFAULT '',
  set_by TEXT NOT NULL DEFAULT '',
  set_at TEXT NOT NULL,
  next_run_at TEXT NOT NULL,
  last_run_at TEXT NOT NULL DEFAULT '',
  last_status TEXT NOT NULL DEFAULT '',
  last_reason TEXT NOT NULL DEFAULT '',
  failures INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (app_name, action)
);
INSERT INTO app_restart_schedule_v2 (app_name, action, schedule, timezone, incarnation, set_by, set_at, next_run_at, last_run_at, last_status, last_reason, failures)
  SELECT app_name, 'restart', schedule, timezone, incarnation, set_by, set_at, next_run_at, last_run_at, last_status, last_reason, failures FROM app_restart_schedule;
DROP TABLE app_restart_schedule; -- compat-break: rebuilt with every row to widen the primary key to app and action
ALTER TABLE app_restart_schedule_v2 RENAME TO app_restart_schedule;
CREATE INDEX app_restart_schedule_next ON app_restart_schedule (next_run_at);
