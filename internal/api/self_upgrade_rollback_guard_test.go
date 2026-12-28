package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

// An attempt that failed before the service stopped changed nothing, even one recorded earlier.
func TestSelfUpgradeRollbackRefusedWhenNothingChanged(t *testing.T) {
	for _, step := range []string{selfupgrade.StepMigrationCheck, selfupgrade.StepSwap} {
		t.Run(step, func(t *testing.T) {
			rt, cookie, _ := newSelfUpgradeRouter(t, true, nil)
			src := t.TempDir()
			snapshot, binary := filepath.Join(src, "db"), filepath.Join(src, "bin")
			for _, p := range []string{snapshot, binary} {
				if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// The only attempt, with its own point: the failed step alone must refuse.
			if _, err := selfupgrade.NewRestorePoints(rt.dataDir).Create(selfupgrade.RestorePoint{ID: "rp-su", AttemptID: "su", Version: "v1.0.0", CreatedAt: time.Now()}, snapshot, binary, ""); err != nil {
				t.Fatal(err)
			}
			if err := selfupgrade.NewJournal(rt.dataDir).Save(selfupgrade.Attempt{
				ID: "su", FromVersion: "v1.0.0", ToVersion: "v1.1.0", Outcome: selfupgrade.OutcomeFailed,
				FailedStep: step, Error: "boom", StartedAt: time.Now(), FinishedAt: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			code, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/self-upgrade/attempts", "")
			var out struct {
				Attempts []selfUpgradeAttemptItem `json:"attempts"`
			}
			if err := json.Unmarshal(body, &out); err != nil || code != http.StatusOK || len(out.Attempts) != 1 {
				t.Fatalf("status %d err %v: %s", code, err, body)
			}
			if f := out.Attempts[0].Failure; f == nil || f.Rollbackable || f.Primary != selfupgrade.FixActionRetry {
				t.Errorf("failure = %+v, want retry only", f)
			}
			code, body = suDo(t, rt, cookie, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/su/rollback", "")
			if code != http.StatusConflict || !strings.Contains(string(body), "no restore point") {
				t.Errorf("rollback = %d %s, want 409", code, body)
			}
		})
	}
}
