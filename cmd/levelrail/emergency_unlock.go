package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/store"
)

// runEmergencyUnlock is the host-side break-glass for the emergency lock: it lifts the deploy
// freeze straight in the data directory. Revoked sessions and tokens stay revoked; mint a root
// token with emergency-token if you need to sign back in.
func runEmergencyUnlock(ctx context.Context, args []string, stdout io.Writer, openStore func(context.Context) (*store.DB, error)) error {
	fs := flag.NewFlagSet("emergency-unlock", flag.ContinueOnError)
	fs.SetOutput(stdout)
	confirm := fs.Bool("yes", false, "confirm lifting the emergency lock")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*confirm {
		return errors.New("this lifts the emergency lock and lets deploys run again: rerun with --yes")
	}
	db, err := openStore(ctx)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer func() { _ = db.Close() }()
	cur, err := db.EmergencyLockState(ctx)
	if err != nil {
		return err
	}
	// Audit first: a lift with no record must not happen.
	id, err := store.NewAuditEntryID()
	if err != nil {
		return err
	}
	if err := db.SaveAuditEntry(ctx, store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "host", ActorName: "emergency-unlock",
		Ability: api.AbilityRoot, Method: "CLI", Path: "emergency-unlock", StatusCode: 200, RemoteAddr: "host",
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: "emergency.unlock",
		Detail: fmt.Sprintf(`{"was_locked":%t}`, cur.Locked),
	}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	was, err := db.ClearEmergencyLock(ctx, "host", time.Now())
	if err != nil {
		return err
	}
	if !was {
		_, _ = fmt.Fprintln(stdout, "the emergency lock was not active")
		return nil
	}
	_, _ = fmt.Fprintln(stdout, "emergency lock lifted; deploys can run again. Sessions and tokens revoked by the lock stay revoked.")
	return nil
}
