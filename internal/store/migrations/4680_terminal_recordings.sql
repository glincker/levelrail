-- Recordings have no foreign key to the app: they outlive it.
CREATE TABLE terminal_recordings (
	id TEXT PRIMARY KEY,
	app_name TEXT NOT NULL,
	incarnation TEXT NOT NULL DEFAULT '',
	container_id TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT '',
	command TEXT NOT NULL DEFAULT '',
	wrapped_key BLOB NOT NULL,
	started_at TEXT NOT NULL,
	ended_at TEXT NOT NULL DEFAULT '',
	exit_code INTEGER NOT NULL DEFAULT 0,
	bytes INTEGER NOT NULL DEFAULT 0,
	chunk_count INTEGER NOT NULL DEFAULT 0,
	masked_count INTEGER NOT NULL DEFAULT 0,
	state TEXT NOT NULL DEFAULT 'recording'
		CHECK (state IN ('recording', 'complete', 'truncated', 'interrupted'))
);

CREATE INDEX terminal_recordings_app ON terminal_recordings (app_name, incarnation, started_at);
CREATE INDEX terminal_recordings_started ON terminal_recordings (started_at);

CREATE TABLE terminal_recording_chunks (
	recording_id TEXT NOT NULL,
	seq INTEGER NOT NULL,
	offset_ms INTEGER NOT NULL DEFAULT 0,
	sealed BLOB NOT NULL,
	PRIMARY KEY (recording_id, seq)
);

CREATE TRIGGER terminal_recordings_drop_chunks AFTER DELETE ON terminal_recordings
BEGIN
	DELETE FROM terminal_recording_chunks WHERE recording_id = OLD.id;
END;
