-- A dev build applied an older 4680. Columns it lacked are added by guardedColumns.
DROP INDEX IF EXISTS terminal_recordings_app;
CREATE INDEX terminal_recordings_app ON terminal_recordings (app_name, incarnation, started_at);
