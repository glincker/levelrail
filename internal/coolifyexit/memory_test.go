package coolifyexit_test

import (
	"testing"

	"github.com/glincker/levelrail/internal/coolifyexit"
	"github.com/glincker/levelrail/internal/platformimport"
)

func TestFitMemory(t *testing.T) {
	const gib = int64(1) << 30
	app := func(id string, limit int64, replicas int) platformimport.App {
		return platformimport.App{SourceID: id, Name: id, MemoryBytes: limit, Replicas: replicas}
	}
	tests := []struct {
		name      string
		apps      []platformimport.App
		dbs       []platformimport.Database
		mode      string
		available int64
		verdict   string
		limit     int64
	}{
		{"fits", []platformimport.App{app("a", gib, 2)}, nil, coolifyexit.ModeDryRun, 4 * gib, coolifyexit.Fits, 2 * gib},
		{"too big", []platformimport.App{app("a", 3*gib, 2)}, nil, coolifyexit.ModeDryRun, 4 * gib, coolifyexit.DoesNotFit, 6 * gib},
		{"an app without a limit", []platformimport.App{app("a", gib, 1), app("b", 0, 1)}, nil, coolifyexit.ModeDryRun, 4 * gib, coolifyexit.FitsUnknown, gib},
		{"a database", []platformimport.App{app("a", gib, 1)}, []platformimport.Database{{SourceID: "d"}}, coolifyexit.ModeDryRun, 4 * gib, coolifyexit.FitsUnknown, gib},
		{"host unreadable", []platformimport.App{app("a", gib, 1)}, nil, coolifyexit.ModeDryRun, 0, coolifyexit.FitsUnknown, gib},
		{"verify mode", []platformimport.App{app("a", gib, 1)}, nil, coolifyexit.ModeVerify, 4 * gib, coolifyexit.FitsUnknown, gib},
		{"no apps", nil, nil, coolifyexit.ModeDryRun, 4 * gib, coolifyexit.FitsUnknown, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &platformimport.Discovery{Apps: tt.apps, Databases: tt.dbs}
			got := coolifyexit.FitMemory(d, &platformimport.Plan{}, tt.mode, tt.available)
			if got.Verdict != tt.verdict || got.LimitBytes != tt.limit {
				t.Errorf("fit = %+v, want %s with limit %d", got, tt.verdict, tt.limit)
			}
		})
	}
}
