package backup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type memTombstones struct {
	rows   []store.BackupTombstone
	nextID int64
}

func (m *memTombstones) AddBackupTombstone(_ context.Context, targetID, key, destination, reason string) error {
	for i := range m.rows {
		if m.rows[i].TargetID == targetID && m.rows[i].ObjectKey == key {
			m.rows[i].Destination, m.rows[i].Reason = destination, reason
			return nil
		}
	}
	m.nextID++
	m.rows = append(m.rows, store.BackupTombstone{ID: m.nextID, TargetID: targetID, ObjectKey: key, Destination: destination, Reason: reason})
	return nil
}

func (m *memTombstones) ListBackupTombstones(_ context.Context, afterID int64, limit int) ([]store.BackupTombstone, error) {
	var out []store.BackupTombstone
	for _, r := range m.rows {
		if r.ID > afterID && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memTombstones) ResolveBackupTombstone(_ context.Context, id int64) error {
	for i, r := range m.rows {
		if r.ID == id {
			m.rows = append(m.rows[:i], m.rows[i+1:]...)
			return nil
		}
	}
	return nil
}

func (m *memTombstones) BumpBackupTombstone(_ context.Context, id int64, reason string) error {
	for i := range m.rows {
		if m.rows[i].ID == id {
			m.rows[i].Attempts++
			m.rows[i].Reason = reason
		}
	}
	return nil
}

func TestPrunedObjectDeleteFailureLeavesTombstoneThatSweepClears(t *testing.T) {
	ts := &memTombstones{}
	deleter := &fakeDeleter{err: errors.New("bucket unreachable")}
	s := &Scheduler{Runner: &fakeScheduledRunner{}, Deleter: deleter, Tombstones: ts}
	ctx := context.Background()

	s.deletePrunedObjects(ctx, "db1", []store.PrunedBackup{{TargetID: "t1", ObjectKey: "db1/a.dump"}, {TargetID: "t1", ObjectKey: "db1/b.dump"}})
	if len(ts.rows) != 2 {
		t.Fatalf("want 2 tombstones after failed deletes, got %d", len(ts.rows))
	}

	s.sweepTombstones(ctx)
	if len(ts.rows) != 2 || ts.rows[0].Attempts != 1 {
		t.Fatalf("failed sweep must keep tombstones and count the attempt, got %+v", ts.rows)
	}

	deleter.err = nil
	s.sweepTombstones(ctx)
	if len(ts.rows) != 0 {
		t.Fatalf("successful sweep must clear tombstones, got %+v", ts.rows)
	}
}

func TestResolveFailureTombstonesObject(t *testing.T) {
	ts := &memTombstones{}
	runner := &fakeScheduledRunner{resolveErr: errors.New("target gone")}
	s := &Scheduler{Runner: runner, Deleter: &fakeDeleter{}, Tombstones: ts}

	s.deletePrunedObjects(context.Background(), "db1", []store.PrunedBackup{{TargetID: "t1", ObjectKey: "db1/a.dump"}})
	if len(ts.rows) != 1 || ts.rows[0].ObjectKey != "db1/a.dump" || ts.rows[0].Destination != "" {
		t.Fatalf("want one tombstone without a destination for the unresolved object, got %+v", ts.rows)
	}
}

func TestTombstoneSweepLeavesOtherDestinationsAlone(t *testing.T) {
	ctx := context.Background()
	ts := &memTombstones{}
	// More rows than one batch, so what is left alone must not hold up the rest.
	for i := range tombstoneSweepBatch + 5 {
		destination := destinationID(Destination{Bucket: "first"})
		if err := ts.AddBackupTombstone(ctx, "t1", fmt.Sprintf("old/%d", i), destination, "denied"); err != nil {
			t.Fatal(err)
		}
	}
	// Without a recorded bucket, such as an expired failed backup, the target as it is now is tried.
	if err := ts.AddBackupTombstone(ctx, "t1", "unrecorded", "", "failed backup expired"); err != nil {
		t.Fatal(err)
	}
	deleter := &fakeDeleter{err: errors.New("denied")}
	s := &Scheduler{Runner: &fakeScheduledRunner{resolveResult: Destination{TargetID: "t1", Bucket: "second"}}, Deleter: deleter, Tombstones: ts}
	s.deletePrunedObjects(ctx, "db1", []store.PrunedBackup{{TargetID: "t1", ObjectKey: "db1/a.dump"}})

	deleter.err, deleter.calls = nil, nil
	s.sweepTombstones(ctx)
	if len(deleter.calls) != 2 || deleter.calls[0].key != "unrecorded" || deleter.calls[1].key != "db1/a.dump" || deleter.calls[1].dest.Bucket != "second" {
		t.Fatalf("deletes = %+v, want only the unrecorded object and the one of the current bucket", deleter.calls)
	}
	if len(ts.rows) != tombstoneSweepBatch+5 {
		t.Fatalf("%d tombstones left, want the %d others still listed", len(ts.rows), tombstoneSweepBatch+5)
	}
	for _, r := range ts.rows {
		if r.Attempts != 0 {
			t.Fatalf("%q was retried: %+v", r.ObjectKey, r)
		}
	}
}

// stuckDeleter fails for every object under stuck/.
type stuckDeleter struct{}

func (stuckDeleter) Delete(_ context.Context, _ Destination, key string) error {
	if strings.HasPrefix(key, "stuck/") {
		return errors.New("denied")
	}
	return nil
}

func TestTombstoneSweepGetsPastObjectsThatAlwaysFail(t *testing.T) {
	ctx := context.Background()
	ts := &memTombstones{}
	stuck := tombstoneSweepBatch + 5
	for i := range stuck {
		if err := ts.AddBackupTombstone(ctx, "t1", fmt.Sprintf("stuck/%d", i), "", "denied"); err != nil {
			t.Fatal(err)
		}
	}
	if err := ts.AddBackupTombstone(ctx, "t1", "newer", "", "timeout"); err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{Runner: &fakeScheduledRunner{}, Deleter: stuckDeleter{}, Tombstones: ts}
	s.sweepTombstones(ctx)
	s.sweepTombstones(ctx)
	if len(ts.rows) != stuck {
		t.Fatalf("%d tombstones left, want only the %d that always fail", len(ts.rows), stuck)
	}
	attempts := 0
	for _, r := range ts.rows {
		attempts += r.Attempts
		if r.Attempts == 0 {
			t.Errorf("%q was never tried", r.ObjectKey)
		}
	}
	// The second run starts over at the oldest once it reached the end.
	if want := 2*tombstoneSweepBatch - 1; attempts != want {
		t.Errorf("%d failed attempts in two runs, want %d", attempts, want)
	}
}

func TestRecordTombstoneIgnoresEmptyKeyAndNilStore(t *testing.T) {
	ts := &memTombstones{}
	recordTombstone(context.Background(), ts, nil, "t1", "", "", errors.New("x"))
	recordTombstone(context.Background(), nil, nil, "t1", "k", "", errors.New("x"))
	if len(ts.rows) != 0 {
		t.Fatalf("nothing should be recorded, got %+v", ts.rows)
	}
}

func TestFinishHistoryWithRetryRecoversFromTransientError(t *testing.T) {
	saved := finishRetryDelays
	finishRetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { finishRetryDelays = saved }()

	calls := 0
	err := FinishWithRetry(context.Background(), func() error {
		calls++
		if calls < 3 {
			return errors.New("database is locked")
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("want success on third call, got err=%v calls=%d", err, calls)
	}

	calls = 0
	err = FinishWithRetry(context.Background(), func() error {
		calls++
		return errors.New("still locked")
	})
	if err == nil || calls != 4 {
		t.Fatalf("want error after 4 calls, got err=%v calls=%d", err, calls)
	}
}
