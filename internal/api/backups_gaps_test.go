package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBackupCoverage_GapsAndSameDisk(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	if err := db.PutExternalApp(t.Context(), store.ExternalApp{Name: "legacy", ComposeProject: "legacy"}); err != nil {
		t.Fatal(err)
	}
	rt.externalApps = db

	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/coverage", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got backupCoverageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := coverageGapResource{Kind: gapKindExternalApp, Name: "legacy", Reason: gapReasonUnmanaged, Action: gapActionReview}
	if len(got.Gaps) != 1 || got.Gaps[0] != want || got.SameDisk {
		t.Fatalf("gaps = %+v, same disk = %v", got.Gaps, got.SameDisk)
	}
	if !rt.onlySameDisk([]store.BackupTarget{{Endpoint: store.LocalEndpointScheme}}) {
		t.Fatal("a local target with no data directory must count as the same disk")
	}
	if rt.onlySameDisk([]store.BackupTarget{{Endpoint: store.LocalEndpointScheme}, {Endpoint: "https://s3.example.com"}}) {
		t.Fatal("a remote destination must clear the warning")
	}
}
