package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRunningWorkHoldsUpgrade(t *testing.T) {
	rt, cookie, launched := newSelfUpgradeRouter(t, true, nil)
	db := rt.apps.(*store.DB)
	insert := func(query string, started time.Time) {
		t.Helper()
		if _, err := db.ExecContext(context.Background(), query, started.UTC().Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	start := func(extra string) int {
		code, _ := suDo(t, rt, cookie, http.MethodPost, "/api/v1/updates/self-upgrade",
			`{"target":"v1.2.0","ack":["ports","`+headingID()+`"]`+extra+`}`)
		return code
	}
	running := func() runningWorkResource {
		code, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/running-work", "")
		var out runningWorkResource
		if code != http.StatusOK || json.Unmarshal(body, &out) != nil {
			t.Fatalf("running work: %d %s", code, body)
		}
		return out
	}

	// Left over rows: an import from before this process, and a move older than the age limit.
	insert(`INSERT INTO database_data_imports (database_name, status, started_at, updated_at) VALUES ('old-db', 'copying', ?1, ?1)`, processStartedAt.Add(-time.Hour))
	insert(`INSERT INTO app_volume_moves (id, service_name, from_node_id, to_node_id, status, started_at) VALUES ('mv-old', 'old', 'a', 'b', 'running', ?)`, time.Now().Add(-72*time.Hour))
	if got := running(); len(got.Keys) != 0 {
		t.Fatalf("left over rows block: %+v", got)
	}

	insert(`INSERT INTO app_volume_moves (id, service_name, from_node_id, to_node_id, status, started_at) VALUES ('mv1', 'web', 'a', 'b', 'running', ?)`, time.Now())
	insert(`INSERT INTO compose_service_backup_runs (id, app, service, status, started_at) VALUES ('cb1', 'shop', 'db', 'running', ?)`, time.Now())
	insert(`INSERT INTO database_data_imports (database_name, status, started_at, updated_at) VALUES ('orders-db', 'copying', ?1, ?1)`, time.Now())
	seen := running()
	if len(seen.Keys) != 3 || len(seen.Items) != 3 {
		t.Fatalf("running = %+v", seen)
	}
	if reason := rt.upgradeHoldReason(context.Background()); !strings.Contains(reason, "1 volume move") || strings.Contains(reason, "orders-db") {
		t.Fatalf("reason must count and not name: %q", reason)
	}
	if code := start(""); code != http.StatusConflict || len(*launched) != 0 {
		t.Fatalf("plain start: %d, launched %d", code, len(*launched))
	}
	keys, err := json.Marshal(seen.Keys)
	if err != nil {
		t.Fatal(err)
	}
	anyway := `,"upgrade_anyway":true,"cut_off":` + string(keys)

	insert(`INSERT INTO app_volume_moves (id, service_name, from_node_id, to_node_id, status, started_at) VALUES ('mv2', 'late', 'a', 'b', 'running', ?)`, time.Now())
	if code := start(anyway); code != http.StatusConflict || len(*launched) != 0 {
		t.Fatalf("work that started after the confirmation must ask again: %d", code)
	}
	insert(`DELETE FROM app_volume_moves WHERE id = 'mv2' AND ? <> ''`, time.Now())
	if code := start(anyway); code != http.StatusAccepted || len(*launched) != 1 {
		t.Fatalf("upgrade anyway: %d, launched %d", code, len(*launched))
	}
}
