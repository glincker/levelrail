package api

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestDocumentDBVersionBumpNeedsRecentVerifiedBackup(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EngineDocumentDB)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineDocumentDB, Version: "pg17-1.0.1"}); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	put := func() int {
		return viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/main/version", `{"version":"pg17-1.2.0"}`).Code
	}
	if got := put(); got != http.StatusConflict {
		t.Fatalf("without a backup status = %d", got)
	}
	target := seedBackupTargetForAPI(t, db)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bh_1", TargetID: target.ID, DatabaseName: "main", ResourceKind: store.BackupResourceKindDatabase, Status: store.BackupStatusRunning, StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, "bh_1", store.BackupStatusSucceeded, 1, "k", "", now); err != nil {
		t.Fatal(err)
	}
	if got := put(); got != http.StatusConflict {
		t.Fatalf("unverified backup status = %d", got)
	}
	if err := db.StartBackupVerification(ctx, store.BackupVerification{ID: "bv_1", BackupHistoryID: "bh_1", Status: store.BackupVerificationStatusRunning, StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupVerification(ctx, "bv_1", store.BackupVerificationStatusPassed, true, true, true, 1, "", now); err != nil {
		t.Fatal(err)
	}
	if got := put(); got != http.StatusOK {
		t.Fatalf("verified backup status = %d", got)
	}
}

func TestDatabaseTunnelAddrsFallBackToLoopback(t *testing.T) {
	state := &docker.ContainerState{
		Networks: []docker.ContainerNetwork{{IPAddress: "172.20.0.2"}},
		Ports:    []docker.PortBinding{{ContainerPort: 10260, HostPort: 31000, HostIP: "0.0.0.0"}},
	}
	if got := databaseTunnelCandidates(state, 10260, "darwin"); !slices.Equal(got, []string{"127.0.0.1:31000", "172.20.0.2:10260"}) {
		t.Fatalf("darwin = %v", got)
	}
	if got := databaseTunnelCandidates(state, 10260, "linux"); !slices.Equal(got, []string{"172.20.0.2:10260", "127.0.0.1:31000"}) {
		t.Fatalf("linux = %v", got)
	}
	state.Ports[0].HostIP = "10.0.0.5"
	if got := databaseTunnelCandidates(state, 10260, "darwin"); !slices.Equal(got, []string{"172.20.0.2:10260"}) {
		t.Fatalf("non loopback bind = %v", got)
	}
}
