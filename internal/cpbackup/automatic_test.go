package cpbackup

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store/storetest"
)

// automaticManager returns a manager whose snapshots are one hour apart, oldest first.
func automaticManager(t *testing.T) (*Manager, func(int, func(context.Context) (Info, error)) []string) {
	t.Helper()
	m := NewManager(storetest.Open(t), t.TempDir())
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	i := 0
	m.now = func() time.Time { i++; return base.Add(time.Duration(i) * time.Hour) }
	return m, func(n int, create func(context.Context) (Info, error)) []string {
		var names []string
		for range n {
			info, err := create(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			names = append(names, info.Name)
		}
		return names
	}
}

func exists(m *Manager, name string) bool {
	_, err := os.Lstat(filepath.Join(m.dir, name))
	return err == nil
}

func requireExists(t *testing.T, m *Manager, want bool, names ...string) {
	t.Helper()
	for _, n := range names {
		if exists(m, n) != want {
			t.Errorf("%s exists = %v, want %v", n, !want, want)
		}
	}
}

func TestAutomaticPruneOnlyTouchesItsClass(t *testing.T) {
	m, take := automaticManager(t)
	manual := take(2, m.Create)
	scheduled := take(2, m.CreateScheduled)
	auto := take(4, m.CreateAutomatic)

	if n, err := m.PruneAutomatic(2, nil); err != nil || n != 2 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	requireExists(t, m, false, auto[:2]...)
	requireExists(t, m, true, auto[2:]...)
	requireExists(t, m, true, manual...)
	requireExists(t, m, true, scheduled...)

	if n, err := m.Prune(1); err != nil || n != 1 {
		t.Fatalf("scheduled prune = %d, %v", n, err)
	}
	requireExists(t, m, true, auto[2:]...)
}

func TestAutomaticPruneKeepsNewestAndProtected(t *testing.T) {
	m, take := automaticManager(t)
	auto := take(4, m.CreateAutomatic)
	if n, err := m.PruneAutomatic(0, []string{auto[0]}); err != nil || n != 2 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	requireExists(t, m, true, auto[0], auto[3])
	requireExists(t, m, false, auto[1], auto[2])
}

func TestAutomaticPruneSparesLastVerifying(t *testing.T) {
	m, take := automaticManager(t)
	auto := take(3, m.CreateAutomatic)
	if err := os.WriteFile(filepath.Join(m.dir, auto[2]), []byte("torn"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := m.PruneAutomatic(1, nil); err != nil || n != 1 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	requireExists(t, m, true, auto[1], auto[2])
}

func TestAutomaticPruneIgnoresSymlinks(t *testing.T) {
	m, take := automaticManager(t)
	auto := take(2, m.CreateAutomatic)
	outside := filepath.Join(t.TempDir(), "keep.db")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := "levelrail-20200101T000000Z.db"
	if err := os.Symlink(outside, filepath.Join(m.dir, link)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.dir, link+automaticSuffix), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := m.PruneAutomatic(1, nil); err != nil || n != 1 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	requireExists(t, m, true, link, auto[1])
}

func TestAutomaticDeleteAndKeepRemoveMarker(t *testing.T) {
	m, take := automaticManager(t)
	auto := take(3, m.CreateAutomatic)
	if err := m.Delete(auto[2]); err != nil {
		t.Fatal(err)
	}
	requireExists(t, m, false, auto[2]+automaticSuffix)
	if err := m.Keep(auto[0]); err != nil {
		t.Fatal(err)
	}
	if n, err := m.PruneAutomatic(1, nil); err != nil || n != 0 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	requireExists(t, m, true, auto[0], auto[1])
	if err := m.Keep("../x"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("keep invalid = %v", err)
	}
}

func TestAutomaticTickPrunesLiveWithScheduleOff(t *testing.T) {
	m, take := automaticManager(t)
	auto := take(4, m.CreateAutomatic)
	log := slog.New(slog.DiscardHandler)
	broken := func() ([]string, error) { return nil, errors.New("unreadable journal") }
	m.tick(context.Background(), Tuning{AutomaticRetain: 1, Protected: broken}, log)
	requireExists(t, m, true, auto...)
	m.tick(context.Background(), Tuning{}, log)
	requireExists(t, m, true, auto...)
	m.tick(context.Background(), Tuning{AutomaticRetain: 3}, log)
	requireExists(t, m, false, auto[0])
	m.tick(context.Background(), Tuning{AutomaticRetain: 1, Protected: func() ([]string, error) { return []string{auto[1]}, nil }}, log)
	requireExists(t, m, true, auto[1], auto[3])
	requireExists(t, m, false, auto[2])
}

func TestAutomaticPruneRemembersNothingToRemove(t *testing.T) {
	m, take := automaticManager(t)
	auto := take(3, m.CreateAutomatic)
	for _, n := range auto {
		if err := os.WriteFile(filepath.Join(m.dir, n), []byte("torn"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hashed, hash := 0, m.hash
	m.hash = func(p string) (int64, string, error) { hashed++; return hash(p) }
	for range 3 {
		if n, err := m.PruneAutomatic(1, nil); err != nil || n != 0 {
			t.Fatalf("prune = %d, %v", n, err)
		}
	}
	if hashed != len(auto) {
		t.Errorf("hashed %d times, want %d", hashed, len(auto))
	}
	take(1, m.CreateAutomatic)
	if n, err := m.PruneAutomatic(1, nil); err != nil || n != 3 {
		t.Fatalf("prune after a good snapshot = %d, %v", n, err)
	}
}

func TestAutomaticKeepLosesToPruneClaim(t *testing.T) {
	m, take := automaticManager(t)
	auto := take(2, m.CreateAutomatic)
	if ours, err := m.claimForPrune(auto[0], automaticSuffix); err != nil || !ours {
		t.Fatalf("claim = %v, %v", ours, err)
	}
	if err := m.Keep(auto[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("keep claimed = %v", err)
	}
	if err := m.Keep(auto[1]); err != nil {
		t.Fatal(err)
	}
	if ours, err := m.claimForPrune(auto[1], automaticSuffix); err != nil || ours {
		t.Fatalf("claim kept = %v, %v", ours, err)
	}
	if n, err := m.PruneAutomatic(1, nil); err != nil || n != 0 {
		t.Fatalf("prune = %d, %v", n, err)
	}
}

func TestAutomaticSameSecondNamesDiffer(t *testing.T) {
	db, dir := storetest.Open(t), t.TempDir()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	names := make([]string, 4)
	errs := make([]error, len(names))
	for i := range names {
		m := NewManager(db, dir)
		m.now = func() time.Time { return at }
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := m.CreateAutomatic(context.Background())
			names[i], errs[i] = info.Name, err
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	if len(slices.Compact(names)) != len(errs) {
		t.Errorf("names = %v", names)
	}
}
