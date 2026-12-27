package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func saveSSHRow(t *testing.T, db *store.DB, id, name, status string, created time.Time) {
	t.Helper()
	rec := store.SSHNodeProvision{ID: id, Name: name, Role: "general", Status: status, CreatedAt: created, UpdatedAt: created}
	if err := db.SaveSSHNodeProvision(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
}

func TestNodeNameTakenBySSHProvisions(t *testing.T) {
	stale := time.Now().Add(-sshNodeProvisionTimeout() - time.Minute)
	cases := []struct {
		name    string
		status  string
		created time.Time
		taken   bool
	}{
		{"ready row of a removed server", store.SSHNodeProvisionStatusReady, stale, false},
		{"failed row", store.SSHNodeProvisionStatusFailed, time.Now(), false},
		{"running install", store.SSHNodeProvisionStatusConnecting, time.Now(), true},
		{"install cut off by a restart", store.SSHNodeProvisionStatusConnecting, stale, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouterWithSSHProvisioning(t, &fakeSSHProvisioner{})
			saveSSHRow(t, db, "sshp-1", "web-1", tc.status, tc.created)
			taken, err := rt.nodeNameTaken(context.Background(), "web-1")
			if err != nil {
				t.Fatal(err)
			}
			if taken != tc.taken {
				t.Fatalf("taken = %v, want %v", taken, tc.taken)
			}
		})
	}
}

func TestListSSHNodeProvisionsTimesOutStaleRows(t *testing.T) {
	rt, db := newTestRouterWithSSHProvisioning(t, &fakeSSHProvisioner{})
	cookie := loginTestSession(t, rt, db)
	saveSSHRow(t, db, "sshp-1", "web-1", store.SSHNodeProvisionStatusConnecting, time.Now().Add(-sshNodeProvisionTimeout()-time.Minute))

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/ssh-node-provisions", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got []sshNodeProvisionResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Status != store.SSHNodeProvisionStatusFailed {
		t.Fatalf("got %+v, want one failed row", got)
	}
}
