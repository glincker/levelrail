package vmruntime

import (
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
