package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/termrec"
)

const auditActionTerminalRecordingEvicted = "terminal.recording.evicted"

const (
	terminalRecordingSweepFirst = 45 * time.Second
	terminalRecordingSweepEvery = time.Hour
	terminalRecordingDrain      = 5 * time.Second
)

// startTerminalRecording wires terminal session recording and its retention sweeper.
// The returned stop waits for ended sessions to be stored.
func startTerminalRecording(ctx context.Context, rt *api.Router, db *store.DB, keys termrec.Keys, logger *slog.Logger) (stop func()) {
	svc := rt.RuntimeSettings()
	if svc == nil {
		return func() {}
	}
	if err := db.InterruptTerminalRecordings(ctx); err != nil {
		logger.Warn("terminal recording: could not close old recordings", slog.String("error", err.Error()))
	}
	set := termrec.ServiceSettings{Svc: svc}
	rec := termrec.New(db, keys, set, nil, logger)
	rt.WithTerminalRecording(rec)
	go termrec.RunSweeper(ctx, db, set, terminalRecordingSweepFirst, terminalRecordingSweepEvery, terminalRecordingEvictedEntry, logger)
	return func() {
		drainCtx, cancel := context.WithTimeout(context.Background(), terminalRecordingDrain)
		defer cancel()
		rec.Wait(drainCtx)
	}
}

// terminalRecordingEvictedEntry is the audit trace of a recording removed to stay under a size limit.
func terminalRecordingEvictedEntry(r store.TerminalRecording) (store.AuditEntry, error) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return store.AuditEntry{}, err
	}
	body, err := json.Marshal(map[string]string{
		"recording": r.ID, "app": r.AppName, "recorded_actor": r.Actor,
		"started_at": r.StartedAt.Format(time.RFC3339), "why": "recording size limit",
	})
	if err != nil {
		return store.AuditEntry{}, err
	}
	return store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "terminal-recording", ActorName: "terminal-recording", Ability: "root",
		Method: "DELETE", Path: "/api/v1/terminal-recordings/" + r.ID, StatusCode: 200,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: auditActionTerminalRecordingEvicted, Detail: string(body),
	}, nil
}
