package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const lockedStackBase = `
services:
  db:
    image: postgres:16-alpine
    environment: {POSTGRES_DB: app}
    volumes: ["data:/var/lib/postgresql/data"]
  api:
    image: nginx:1.27
  web:
    image: nginx:1.27
    ports: ["80"]
`

func TestComposeDeployHonoursMemberLock(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	const path = "/api/v1/apps/stack/compose"
	composeDo(t, rt, cookie, http.MethodPost, path, lockedStackBase, http.StatusOK)
	protectForTest(t, db, "stack-db")
	before, err := db.GetDesiredService(ctx, "stack-db")
	if err != nil {
		t.Fatal(err)
	}

	// The api changes, the protected db does not: the deploy runs and leaves the db row alone.
	apiOnly := strings.Replace(lockedStackBase, "nginx:1.27", "nginx:1.28", 1)
	var dep composeDeployResponse
	if err := json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, path, apiOnly, http.StatusOK), &dep); err != nil {
		t.Fatal(err)
	}
	if len(dep.Services) != 3 {
		t.Errorf("response lists %d services, want the protected one too", len(dep.Services))
	}
	after, err := db.GetDesiredService(ctx, "stack-db")
	if err != nil || after.Rev != before.Rev {
		t.Fatalf("protected member was written: %v, %v", after, err)
	}

	for name, tc := range map[string]struct{ body, want string }{
		"image":   {strings.Replace(apiOnly, "postgres:16-alpine", "postgres:17-alpine", 1), "stack-db would change: image"},
		"env":     {strings.Replace(apiOnly, "POSTGRES_DB: app", "POSTGRES_DB: other", 1), "stack-db would change: env"},
		"removed": {"services:\n  web:\n    image: nginx:1.99\n", "stack-db would be removed"},
	} {
		got := string(composeDo(t, rt, cookie, http.MethodPost, path, tc.body, http.StatusLocked))
		if !strings.Contains(got, tc.want) || !strings.Contains(got, "apps unprotect stack-db") || !strings.Contains(got, "demo week") {
			t.Errorf("%s: refusal = %s, want %q", name, got, tc.want)
		}
	}
	// The refused deploys also changed web, which must not have moved.
	if web, err := db.GetDesiredService(ctx, "stack-web"); err != nil || web.Image != "nginx:1.27" {
		t.Errorf("web after refused deploys = %+v, %v", web, err)
	}
	if got := string(composeDo(t, rt, cookie, http.MethodPost, path+"/redeploy", `{}`, http.StatusLocked)); !strings.Contains(got, "stack-db would be recreated") {
		t.Errorf("redeploy refusal = %s", got)
	}
	composeDo(t, rt, cookie, http.MethodPost, path+"/redeploy", `{"service":"web"}`, http.StatusAccepted)

	var view composeStackResource
	if err := json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, path, "", http.StatusOK), &view); err != nil {
		t.Fatal(err)
	}
	for _, s := range view.Services {
		if s.Protected != (s.Name == "stack-db") || (s.Protected && s.ProtectedReason != "demo week") {
			t.Errorf("view of %s: protected=%v reason=%q", s.Name, s.Protected, s.ProtectedReason)
		}
	}
}

func TestComposeRollbackHonoursMemberLock(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	const path = "/api/v1/apps/stack/compose"
	composeDo(t, rt, cookie, http.MethodPost, path, lockedStackBase, http.StatusOK)
	composeDo(t, rt, cookie, http.MethodPost, path, strings.Replace(lockedStackBase, "nginx:1.27", "nginx:1.28", 1), http.StatusOK)
	protectForTest(t, db, "stack-api")
	got := string(composeDo(t, rt, cookie, http.MethodPost, path+"/rollback", "", http.StatusLocked))
	if !strings.Contains(got, "stack-api would change: image") {
		t.Errorf("rollback refusal = %s", got)
	}
}

func TestComposePruneKeepsLockedMember(t *testing.T) {
	t.Parallel()
	for name, unreadable := range map[string]bool{"protected": false, "unreadable": true} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			ctx := context.Background()
			seedApp(t, db, "web")
			seedApp(t, db, "worker")
			if unreadable {
				rt.apps = unreadableLockStore{db}
			} else {
				protectForTest(t, db, "worker")
			}
			prev := []store.DesiredService{{Name: "web"}, {Name: "worker"}}
			if kept := rt.pruneStaleComposeServices(ctx, "web", prev, prev[:1]); !slices.Equal(kept, []string{"worker"}) {
				t.Errorf("kept = %v, want worker", kept)
			}
			if _, err := db.GetDesiredService(ctx, "worker"); err != nil {
				t.Errorf("worker after prune: %v", err)
			}
		})
	}
}

func TestComposeLockGateRefusesUnreadableLock(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.apps = unreadableLockStore{db}
	members := []store.DesiredService{{Name: "stack-db"}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/stack/compose", nil)
	if _, ok := rt.composeLockGate(w, r, composeLockInput{app: "stack", previous: members, next: members, pending: &pendingComposeSecrets{rt: rt}}); ok || w.Code != http.StatusInternalServerError {
		t.Fatalf("composeLockGate() ok=%v status=%d, want a refusal", ok, w.Code)
	}
}
