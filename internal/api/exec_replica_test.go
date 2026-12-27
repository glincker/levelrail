package api

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestExecReplica(t *testing.T) {
	cases := []struct {
		query    string
		replicas int
		want     int
		wantErr  bool
	}{
		{query: "", replicas: 0, want: 0},
		{query: "?replica=0", replicas: 0, want: 0},
		{query: "?replica=2", replicas: 3, want: 2},
		{query: "?replica=3", replicas: 3, wantErr: true},
		{query: "?replica=-1", replicas: 3, wantErr: true},
		{query: "?replica=x", replicas: 3, wantErr: true},
		{query: "?replica=1", replicas: 0, wantErr: true},
	}
	for _, tc := range cases {
		r := httptest.NewRequest("POST", "/api/v1/apps/web/exec"+tc.query, nil)
		got, err := execReplica(r, &store.DesiredService{Replicas: tc.replicas})
		if (err != nil) != tc.wantErr {
			t.Errorf("%q with %d replicas: err = %v, wantErr %v", tc.query, tc.replicas, err, tc.wantErr)
		}
		if got != tc.want {
			t.Errorf("%q with %d replicas: replica = %d, want %d", tc.query, tc.replicas, got, tc.want)
		}
	}
}

func TestExecAuditNamesReplicaAndNode(t *testing.T) {
	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}, execReader: io.NopCloser(strings.NewReader("ok"))}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	svc := store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Replicas: 2}
	if err := db.SaveDesiredService(t.Context(), svc); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, "POST", "/api/v1/apps/web/exec?replica=1", `{"command":"id"}`))
	if rec.Code != 200 {
		t.Fatalf("exec = %d %s", rec.Code, rec.Body.String())
	}
	entries, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Path, "/exec") {
			if want := `{"node_id":"` + NodeGuardrailLocalID + `","replica":"1"}`; e.Detail != want {
				t.Errorf("detail = %s, want %s", e.Detail, want)
			}
			return
		}
	}
	t.Fatal("exec left no audit row")
}
