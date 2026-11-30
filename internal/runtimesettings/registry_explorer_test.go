package runtimesettings

import (
	"context"
	"testing"
)

func TestExplorerSuperuserReadsDefaultsToWarn(t *testing.T) {
	var found bool
	for _, d := range Definitions() {
		if d.Key == KeyExplorerSuperuserReads {
			found = true
			if d.Default != "warn" || d.Env != "" || d.Apply != ApplyLive {
				t.Fatalf("definition = %+v", d)
			}
		}
	}
	if !found {
		t.Fatal("setting not registered")
	}
	var s *Service
	if got := s.ExplorerSuperuserReads(context.Background()); got != "warn" {
		t.Fatalf("nil service = %q", got)
	}
}
