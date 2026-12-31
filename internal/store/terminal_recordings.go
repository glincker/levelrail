package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Fixed width so string order in SQL is time order.
const terminalRecordingTimeLayout = "2006-01-02T15:04:05.000000000Z"

// Terminal recording states.
const (
	TerminalRecordingRecording   = "recording"
	TerminalRecordingComplete    = "complete"
	TerminalRecordingTruncated   = "truncated"
	TerminalRecordingInterrupted = "interrupted"
)

// ErrTerminalRecordingNotFound is returned for an unknown recording id.
var ErrTerminalRecordingNotFound = errors.New("store: terminal recording not found")

// TerminalRecording is one recorded terminal session, without its output.
type TerminalRecording struct {
	ID          string
	AppName     string
	Incarnation string
	ContainerID string
	Actor       string
	Command     string
	// WrappedKey is the recording's own data key, wrapped by the master key.
	WrappedKey  []byte
	StartedAt   time.Time
	EndedAt     time.Time
	ExitCode    int
	Bytes       int64
	ChunkCount  int
	MaskedCount int
	State       string
}

// TerminalRecordingChunk is one sealed piece of output.
type TerminalRecordingChunk struct {
	Seq      int
	OffsetMS int64
	Sealed   []byte
}

const terminalRecordingColumns = `id, app_name, incarnation, container_id, actor, command, wrapped_key, started_at, ended_at, exit_code, bytes, chunk_count, masked_count, state`

// CreateTerminalRecording inserts a recording in the recording state.
func (db *DB) CreateTerminalRecording(ctx context.Context, r TerminalRecording) error {
	_, err := db.ExecContext(ctx, `INSERT INTO terminal_recordings (id, app_name, incarnation, container_id, actor, command, wrapped_key, started_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.AppName, r.Incarnation, r.ContainerID, r.Actor, r.Command, r.WrappedKey, r.StartedAt.UTC().Format(terminalRecordingTimeLayout))
	if err != nil {
		return fmt.Errorf("store: create terminal recording: %w", err)
	}
	return nil
}

// AddTerminalRecordingChunk appends a sealed chunk and counts its stored size.
// It does nothing when the recording was deleted meanwhile.
func (db *DB) AddTerminalRecordingChunk(ctx context.Context, id string, c TerminalRecordingChunk) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: add terminal chunk: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE terminal_recordings SET bytes = bytes + ?, chunk_count = chunk_count + 1 WHERE id = ?`, len(c.Sealed), id)
	if err != nil {
		return fmt.Errorf("store: add terminal chunk: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: add terminal chunk: %w", err)
	}
	if n == 0 {
		return ErrTerminalRecordingNotFound
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO terminal_recording_chunks (recording_id, seq, offset_ms, sealed) VALUES (?, ?, ?, ?)`,
		id, c.Seq, c.OffsetMS, c.Sealed); err != nil {
		return fmt.Errorf("store: add terminal chunk: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: add terminal chunk: %w", err)
	}
	return nil
}

// FinishTerminalRecording closes a recording with its final state.
func (db *DB) FinishTerminalRecording(ctx context.Context, id, state string, exitCode, masked int, endedAt time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE terminal_recordings SET state = ?, exit_code = ?, masked_count = ?, ended_at = ? WHERE id = ?`,
		state, exitCode, masked, endedAt.UTC().Format(terminalRecordingTimeLayout), id)
	if err != nil {
		return fmt.Errorf("store: finish terminal recording: %w", err)
	}
	return nil
}

// InterruptTerminalRecordings closes recordings a previous process left open. They end at their last
// stored chunk, the latest moment known to be recorded.
func (db *DB) InterruptTerminalRecordings(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `UPDATE terminal_recordings SET state = 'interrupted',
		ended_at = MAX(started_at, strftime('%Y-%m-%dT%H:%M:%f', started_at, printf('+%.3f seconds',
			COALESCE((SELECT MAX(offset_ms) FROM terminal_recording_chunks WHERE recording_id = terminal_recordings.id), 0) / 1000.0)) || '000000Z')
		WHERE state = 'recording'`)
	if err != nil {
		return fmt.Errorf("store: interrupt terminal recordings: %w", err)
	}
	return nil
}

// GetTerminalRecording returns one recording.
func (db *DB) GetTerminalRecording(ctx context.Context, id string) (TerminalRecording, error) {
	rows, err := db.queryTerminalRecordings(ctx, `SELECT `+terminalRecordingColumns+` FROM terminal_recordings WHERE id = ?`, id)
	if err != nil {
		return TerminalRecording{}, err
	}
	if len(rows) == 0 {
		return TerminalRecording{}, ErrTerminalRecordingNotFound
	}
	return rows[0], nil
}

// ListAppTerminalRecordings returns one app incarnation's recordings, newest first.
func (db *DB) ListAppTerminalRecordings(ctx context.Context, app, incarnation string, limit int) ([]TerminalRecording, error) {
	return db.queryTerminalRecordings(ctx, `SELECT `+terminalRecordingColumns+` FROM terminal_recordings WHERE app_name = ? AND incarnation = ? ORDER BY started_at DESC LIMIT ?`,
		app, incarnation, limit)
}

// ListTerminalRecordingApps returns the name of every app with a recording, deleted apps included.
func (db *DB) ListTerminalRecordingApps(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT app_name FROM terminal_recordings ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list terminal recording apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan terminal recording app: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list terminal recording apps: %w", err)
	}
	return out, nil
}

// ListTerminalRecordings returns the recordings of the named apps, deleted ones included, newest first.
func (db *DB) ListTerminalRecordings(ctx context.Context, apps []string, limit int) ([]TerminalRecording, error) {
	encoded, err := json.Marshal(apps)
	if err != nil {
		return nil, fmt.Errorf("store: encode terminal recording apps: %w", err)
	}
	return db.queryTerminalRecordings(ctx, `SELECT `+terminalRecordingColumns+` FROM terminal_recordings
		WHERE app_name IN (SELECT value FROM json_each(?)) ORDER BY started_at DESC LIMIT ?`, string(encoded), limit)
}

func (db *DB) queryTerminalRecordings(ctx context.Context, query string, args ...any) ([]TerminalRecording, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list terminal recordings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TerminalRecording
	for rows.Next() {
		var r TerminalRecording
		var started, ended string
		if err := rows.Scan(&r.ID, &r.AppName, &r.Incarnation, &r.ContainerID, &r.Actor, &r.Command, &r.WrappedKey, &started, &ended,
			&r.ExitCode, &r.Bytes, &r.ChunkCount, &r.MaskedCount, &r.State); err != nil {
			return nil, fmt.Errorf("store: scan terminal recording: %w", err)
		}
		r.StartedAt, _ = time.Parse(terminalRecordingTimeLayout, started)
		if ended != "" {
			r.EndedAt, _ = time.Parse(terminalRecordingTimeLayout, ended)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list terminal recordings: %w", err)
	}
	return out, nil
}

// ListTerminalRecordingChunks returns up to limit chunks with seq above after.
func (db *DB) ListTerminalRecordingChunks(ctx context.Context, id string, after, limit int) ([]TerminalRecordingChunk, error) {
	rows, err := db.QueryContext(ctx, `SELECT seq, offset_ms, sealed FROM terminal_recording_chunks WHERE recording_id = ? AND seq > ? ORDER BY seq LIMIT ?`, id, after, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list terminal chunks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TerminalRecordingChunk
	for rows.Next() {
		var c TerminalRecordingChunk
		if err := rows.Scan(&c.Seq, &c.OffsetMS, &c.Sealed); err != nil {
			return nil, fmt.Errorf("store: scan terminal chunk: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list terminal chunks: %w", err)
	}
	return out, nil
}

// DeleteTerminalRecording removes a recording and, by trigger, its chunks.
func (db *DB) DeleteTerminalRecording(ctx context.Context, id string) error {
	return deleteTerminalRecording(ctx, db, id)
}

func deleteTerminalRecording(ctx context.Context, x auditExecer, id string) error {
	res, err := x.ExecContext(ctx, `DELETE FROM terminal_recordings WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete terminal recording: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete terminal recording: %w", err)
	}
	if n == 0 {
		return ErrTerminalRecordingNotFound
	}
	return nil
}

// PruneTerminalRecordings removes finished recordings older than cutoff (when not zero), then each
// app's oldest finished ones until that app holds at most maxAppBytes (when positive). If all apps
// together still exceed maxTotalBytes (when positive), the app holding the most loses its oldest
// first. It returns the recordings removed for size. Each of those is removed together with the
// entry audit builds for it, and stays when that entry cannot be built or saved.
func (db *DB) PruneTerminalRecordings(ctx context.Context, cutoff time.Time, maxAppBytes, maxTotalBytes int64, audit func(TerminalRecording) (AuditEntry, error)) ([]TerminalRecording, error) {
	if !cutoff.IsZero() {
		if _, err := db.ExecContext(ctx, `DELETE FROM terminal_recordings WHERE state != 'recording' AND started_at < ?`,
			cutoff.UTC().Format(terminalRecordingTimeLayout)); err != nil {
			return nil, fmt.Errorf("store: prune terminal recordings: %w", err)
		}
	}
	var evicted []TerminalRecording
	if maxAppBytes > 0 {
		over, err := db.terminalRecordingsOverAppCap(ctx, maxAppBytes)
		if err != nil {
			return nil, err
		}
		if evicted, err = db.evictTerminalRecordings(ctx, over, audit); err != nil {
			return evicted, err
		}
	}
	if maxTotalBytes > 0 {
		over, err := db.terminalRecordingsOverTotalCap(ctx, maxTotalBytes)
		if err != nil {
			return evicted, err
		}
		more, err := db.evictTerminalRecordings(ctx, over, audit)
		return append(evicted, more...), err
	}
	return evicted, nil
}

func (db *DB) terminalRecordingsOverAppCap(ctx context.Context, maxAppBytes int64) ([]TerminalRecording, error) {
	// A recording goes when it and everything newer in its app exceed the cap. Live ones count but stay.
	return db.queryTerminalRecordings(ctx, `SELECT `+terminalRecordingColumns+` FROM (
			SELECT *, SUM(bytes) OVER (
				PARTITION BY app_name, incarnation
				ORDER BY state = 'recording' DESC, started_at DESC, id DESC
				ROWS UNBOUNDED PRECEDING
			) AS held FROM terminal_recordings
		) WHERE held > ? AND state != 'recording' ORDER BY started_at, id`, maxAppBytes)
}

// terminalRecordingsOverTotalCap picks the oldest finished recording of whichever app holds the
// most, again and again, until the rest fit. Live ones count but stay.
func (db *DB) terminalRecordingsOverTotalCap(ctx context.Context, maxTotalBytes int64) ([]TerminalRecording, error) {
	all, err := db.queryTerminalRecordings(ctx, `SELECT `+terminalRecordingColumns+` FROM terminal_recordings ORDER BY started_at, id`)
	if err != nil {
		return nil, err
	}
	type appUse struct {
		bytes    int64
		finished []TerminalRecording
	}
	var total int64
	var apps []*appUse
	byApp := map[[2]string]*appUse{}
	for _, r := range all {
		key := [2]string{r.AppName, r.Incarnation}
		use := byApp[key]
		if use == nil {
			use = &appUse{}
			byApp[key] = use
			apps = append(apps, use)
		}
		total += r.Bytes
		use.bytes += r.Bytes
		if r.State != TerminalRecordingRecording {
			use.finished = append(use.finished, r)
		}
	}
	var over []TerminalRecording
	for total > maxTotalBytes {
		var largest *appUse
		for _, use := range apps {
			if len(use.finished) > 0 && (largest == nil || use.bytes > largest.bytes) {
				largest = use
			}
		}
		if largest == nil {
			break
		}
		oldest := largest.finished[0]
		largest.finished = largest.finished[1:]
		largest.bytes -= oldest.Bytes
		total -= oldest.Bytes
		over = append(over, oldest)
	}
	return over, nil
}

// evictTerminalRecordings deletes over and returns those this call removed.
func (db *DB) evictTerminalRecordings(ctx context.Context, over []TerminalRecording, audit func(TerminalRecording) (AuditEntry, error)) ([]TerminalRecording, error) {
	var evicted []TerminalRecording
	for _, r := range over {
		err := db.evictTerminalRecording(ctx, r, audit)
		if errors.Is(err, ErrTerminalRecordingNotFound) {
			continue
		}
		if err != nil {
			return evicted, err
		}
		evicted = append(evicted, r)
	}
	return evicted, nil
}

func (db *DB) evictTerminalRecording(ctx context.Context, r TerminalRecording, audit func(TerminalRecording) (AuditEntry, error)) error {
	entry, err := audit(r)
	if err != nil {
		return fmt.Errorf("store: evict terminal recording: audit entry: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: evict terminal recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := deleteTerminalRecording(ctx, tx, r.ID); err != nil {
		return err
	}
	if err := SaveAuditEntryTx(ctx, tx, entry); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: evict terminal recording: commit: %w", err)
	}
	return nil
}

// rotateTerminalRecordingKeysTx rewraps every recording key inside the master key rotation.
func rotateTerminalRecordingKeysTx(ctx context.Context, tx *sql.Tx, rewrap func(name string, wrapped []byte) ([]byte, error)) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, wrapped_key FROM terminal_recordings`)
	if err != nil {
		return fmt.Errorf("store: rotate terminal recording keys: list: %w", err)
	}
	keys := map[string][]byte{}
	for rows.Next() {
		var id string
		var wrapped []byte
		if err := rows.Scan(&id, &wrapped); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: rotate terminal recording keys: scan: %w", err)
		}
		keys[id] = wrapped
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return fmt.Errorf("store: rotate terminal recording keys: %w", rowsErr)
	}
	for id, wrapped := range keys {
		rewrapped, err := rewrap("terminal recording "+id, wrapped)
		if err != nil {
			return fmt.Errorf("store: rotate terminal recording keys: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE terminal_recordings SET wrapped_key = ? WHERE id = ?`, rewrapped, id); err != nil {
			return fmt.Errorf("store: rotate terminal recording keys: update %q: %w", id, err)
		}
	}
	return nil
}
