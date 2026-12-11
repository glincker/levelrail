package cpbackup

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

func TestStandbyStatusAndRestore(t *testing.T) {
	e := newDREnv(t)
	e.configure(nil)
	ctx := context.Background()
	cfg := StandbyConfig{Interval: time.Minute, StaleAfter: 10 * time.Minute}
	b := &Standby{Svc: e.svc, DBPath: filepath.Join(e.dir, "levelrail.db"), Config: func(context.Context) StandbyConfig { return cfg }}
	want := func(state string) StandbyStatus {
		t.Helper()
		st := b.Status(ctx)
		if st.State != state {
			t.Fatalf("state = %q (%s), want %q", st.State, st.Error, state)
		}
		return st
	}

	want(StandbyOff)
	cfg.TargetID = "main"
	want(StandbyPending)
	if err := b.Sync(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	st := want(StandbyFresh)
	if !strings.HasPrefix(st.ObjectKey, StandbyPrefix+"/") || st.SizeBytes == 0 {
		t.Fatalf("status = %+v", st)
	}
	e.clock.Advance(11 * time.Minute)
	want(StandbyStale)
	if err := b.Sync(ctx); err != nil {
		t.Fatalf("idle sync: %v", err)
	}
	st = want(StandbyFresh)

	live := filepath.Join(t.TempDir(), "levelrail.db")
	if _, err := Restore(ctx, NewBucketSource(newBucket(t, e.srv), st.ObjectKey), RestoreOptions{LivePath: live, Identities: []age.Identity{e.id}}); err != nil {
		t.Fatalf("restore from standby: %v", err)
	}

	if err := newBucket(t, e.srv).Delete(ctx, st.ObjectKey); err != nil {
		t.Fatal(err)
	}
	if err := b.Sync(ctx); err == nil {
		t.Fatal("sync of a deleted copy: want error")
	}
	want(StandbyFailed)
	if err := b.Sync(ctx); err != nil {
		t.Fatalf("resync: %v", err)
	}
	want(StandbyFresh)

	cfg.TargetID = "nope"
	want(StandbyPending)
	if err := b.Sync(ctx); err == nil {
		t.Fatal("unknown target: want error")
	}
	if got := want(StandbyFailed); strings.Contains(got.Error, "nope") || got.LastSyncAt != nil {
		t.Fatalf("status = %+v", got)
	}
}

func TestStandbyRecipientChangeAndVeto(t *testing.T) {
	e := newDREnv(t)
	e.configure(nil)
	ctx := context.Background()
	cfg := StandbyConfig{TargetID: "main", Interval: time.Hour, StaleAfter: 2 * time.Hour}
	veto := false
	b := &Standby{Svc: e.svc, DBPath: filepath.Join(e.dir, "levelrail.db"),
		Config: func(context.Context) StandbyConfig { return cfg },
		Allowed: func(context.Context, string) error {
			if veto {
				return errors.New("no")
			}
			return nil
		}}

	e.svc.backupMu.Lock()
	if err := b.Sync(ctx); err != nil {
		t.Fatalf("busy sync: %v", err)
	}
	e.svc.backupMu.Unlock()
	if !b.due(ctx) {
		t.Fatal("a busy lock must not consume the interval")
	}

	assertBothSlots := func(id *age.X25519Identity) {
		t.Helper()
		if err := b.Sync(ctx); err != nil {
			t.Fatalf("sync: %v", err)
		}
		key, _ := b.rep.lastObject()
		for _, slot := range replicaSlots {
			k := key[:strings.LastIndex(key, "/")+1] + "slot-" + slot + ".db.age"
			live := filepath.Join(t.TempDir(), "levelrail.db")
			if _, err := Restore(ctx, NewBucketSource(newBucket(t, e.srv), k), RestoreOptions{LivePath: live, Identities: []age.Identity{id}}); err != nil {
				t.Fatalf("restore %s: %v", slot, err)
			}
		}
	}
	assertBothSlots(e.id)

	next, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	e.configure(func(u *ConfigUpdate) { u.Recipients = []string{next.Recipient().String()} })
	if st := b.Status(ctx); st.State != StandbyPending {
		t.Fatalf("state = %q, want pending", st.State)
	}
	if !b.due(ctx) {
		t.Fatal("recipient change must be due at once")
	}
	assertBothSlots(next)

	veto = true
	if err := b.Sync(ctx); err == nil {
		t.Fatal("vetoed target: want error")
	}
	if st := b.Status(ctx); st.State != StandbyFailed {
		t.Fatalf("state = %q, want failed", st.State)
	}
	if err := b.Check(ctx, "main"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("check = %v, want invalid", err)
	}
}
