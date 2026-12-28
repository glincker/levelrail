package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type failingBackupProtection struct {
	*fakeBackupProtection
	err error
}

func (f *failingBackupProtection) Health(context.Context) ([]backup.ResourceHealth, error) {
	return nil, f.err
}

func TestLossItemFrom(t *testing.T) {
	drilledAt := "2026-12-27T00:00:00Z"
	proven := restoreProofResource{Kind: "volume", Name: "data", State: proofProven, LatestBackupID: "bh_1", RPOSeconds: 60, LastPassedAt: drilledAt}
	noBackup := restoreProofResource{Kind: "volume", Name: "data", State: proofNever}
	cases := []struct {
		name             string
		res              restoreProofResource
		known, onlyLocal bool
		want             string
		age              int64
	}{
		{"proven", proven, true, false, proofProven, 60},
		{"health unreadable", proven, false, false, lossUnknown, 0},
		{"only copy is local", proven, true, true, lossLocalOnly, 0},
		{"never backed up", noBackup, true, false, lossNoBackup, 0},
	}
	for _, tc := range cases {
		got := lossItemFrom(tc.res, "web", tc.known, tc.onlyLocal)
		if got.Status != tc.want || got.BackupAgeSeconds != tc.age {
			t.Errorf("%s: got %+v, want status %q age %d", tc.name, got, tc.want, tc.age)
		}
	}
}

func TestFailureSimulationReportsData(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	seedMNNode(t, db, "n1", nil)
	seedMNNode(t, db, "n2", nil)
	seedMNApp(t, db, "n1")
	svc, err := db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Volumes = []store.ServiceVolume{{Name: store.ServiceVolumeName("web", "data"), ContainerPath: "/data"}}
	if err := db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	fake := &fakeBackupProtection{health: []backup.ResourceHealth{{
		Kind: store.BackupResourceKindVolume, AppName: "web", ResourceName: "data",
		LastBackup: &backup.HealthBackup{ID: "bh_1", At: at},
	}}}
	rt.backupProtection = fake
	get := func() failureSimulationResponse {
		t.Helper()
		rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/failure-simulation?node=n1", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var out failureSimulationResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := get()
	if len(got.Data.Items) != 1 || got.Data.Items[0].Status != proofNever || got.Data.Proven != 0 || got.Data.Unproven != 1 {
		t.Fatalf("undrilled backup must not count as proven: %+v", got.Data)
	}
	if got.Data.Items[0].BackupAgeSeconds < 3500 || got.ControlPlaneLost {
		t.Fatalf("age or control plane flag wrong: %+v", got)
	}

	fake.health[0].LastVerifiedRestore = &backup.DrillSummary{At: at, Status: store.DrillStatusPassed}
	if got = get(); got.Data.Proven != 1 || got.Data.OldestProvenBackupAgeSeconds < 3500 {
		t.Fatalf("passed drill should prove it: %+v", got.Data)
	}

	rt.backupProtection = &failingBackupProtection{fakeBackupProtection: fake, err: errors.New("boom")}
	if got = get(); got.Data.Unknown != 1 || got.Data.Proven != 0 {
		t.Fatalf("unreadable health must be unknown: %+v", got.Data)
	}
}
