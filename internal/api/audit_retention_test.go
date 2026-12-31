package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type mockAuditStore struct {
	deletedOlderThan time.Time
	returnedDeleted  int64
	returnedError    error
	callCount        int
}

func (m *mockAuditStore) DeleteAuditEntriesOlderThan(_ context.Context, cutoff time.Time) (int64, error) {
	m.deletedOlderThan = cutoff
	m.callCount++
	return m.returnedDeleted, m.returnedError
}

func (m *mockAuditStore) SaveAuditEntry(_ context.Context, _ store.AuditEntry) error {
	return nil
}

func (m *mockAuditStore) ListAuditEntries(_ context.Context, _ int, _ *time.Time, _ store.AuditEntryFilter) ([]store.AuditEntry, error) {
	return nil, nil
}

func TestPurgeOldAuditEntries(t *testing.T) {
	mock := &mockAuditStore{returnedDeleted: 42}

	rt := &Router{
		auditLog:          mock,
		auditLogRetention: 24 * time.Hour,
	}

	before := time.Now().UTC()

	n, err := rt.PurgeOldAuditEntries(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 42 {
		t.Errorf("deleted = %d, want 42", n)
	}

	after := time.Now().UTC()

	expectedMin := before.Add(-24 * time.Hour)
	expectedMax := after.Add(-24 * time.Hour)

	if mock.deletedOlderThan.Before(expectedMin) || mock.deletedOlderThan.After(expectedMax) {
		t.Errorf("cutoff = %v, want between %v and %v", mock.deletedOlderThan, expectedMin, expectedMax)
	}
}

func TestPurgeOldAuditEntries_DefaultRetention(t *testing.T) {
	mock := &mockAuditStore{returnedDeleted: 7}

	rt := &Router{
		auditLog: mock,
	}

	before := time.Now().UTC()

	n, err := rt.PurgeOldAuditEntries(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 7 {
		t.Errorf("deleted = %d, want 7", n)
	}

	after := time.Now().UTC()

	expectedMin := before.Add(-defaultAuditLogRetention)
	expectedMax := after.Add(-defaultAuditLogRetention)

	if mock.deletedOlderThan.Before(expectedMin) || mock.deletedOlderThan.After(expectedMax) {
		t.Errorf("cutoff = %v, want between %v and %v", mock.deletedOlderThan, expectedMin, expectedMax)
	}
}

type signalAuditStore struct {
	*mockAuditStore
	called chan struct{}
}

func (s signalAuditStore) DeleteAuditEntriesOlderThan(context.Context, time.Time) (int64, error) {
	select {
	case s.called <- struct{}{}:
	default:
	}
	return 0, s.returnedError
}

// awaitSweeps waits for two runs, so a sweeper that stops after one (or after an error) fails.
func awaitSweeps(t *testing.T, called <-chan struct{}) {
	t.Helper()
	for range 2 {
		select {
		case <-called:
		case <-time.After(5 * time.Second):
			t.Fatal("the sweeper did not run")
		}
	}
}

func TestRunAuditLogSweeper(t *testing.T) {
	st := signalAuditStore{&mockAuditStore{returnedDeleted: 1}, make(chan struct{}, 2)}
	rt := &Router{auditLog: st, logger: discardLogger()}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.RunAuditLogSweeper(ctx, 5*time.Millisecond)
	awaitSweeps(t, st.called)
}

func TestRunAuditLogSweeper_Error(t *testing.T) {
	st := signalAuditStore{&mockAuditStore{returnedError: errors.New("mock error")}, make(chan struct{}, 2)}
	rt := &Router{auditLog: st, logger: discardLogger()}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.RunAuditLogSweeper(ctx, 5*time.Millisecond)
	awaitSweeps(t, st.called)
}
