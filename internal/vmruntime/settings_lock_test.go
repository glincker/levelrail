package vmruntime

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestUpdateKeepsEveryConcurrentChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Save(path, Settings{}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := Update(path, func(s *Settings) error { s.CPUs++; return nil }); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if s, err := Load(path); err != nil || s.CPUs != 40 {
		t.Fatalf("cpus=%d err=%v", s.CPUs, err)
	}
}

func TestOnlyOneLifecycleOperationAtATime(t *testing.T) {
	path := LifecyclePath(t.TempDir())
	if _, busy := CurrentOperation(path); busy {
		t.Fatal("busy before anything ran")
	}
	release, err := BeginOperation(path, "init")
	if err != nil {
		t.Fatal(err)
	}
	_, err = BeginOperation(path, "start")
	var busyErr *BusyError
	if !errors.As(err, &busyErr) || busyErr.Op.Name != "init" {
		t.Fatalf("second operation: %v", err)
	}
	if op, busy := CurrentOperation(path); !busy || op.Name != "init" || op.Since == "" {
		t.Fatalf("current = %+v %t", op, busy)
	}
	release()
	if _, busy := CurrentOperation(path); busy {
		t.Fatal("still busy after release")
	}
	again, err := BeginOperation(path, "start")
	if err != nil {
		t.Fatal(err)
	}
	again()
}
