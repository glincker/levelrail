package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const runKeyValue = `{"value":"--require /tmp/x.js"}`

// parkMountedApp deletes web into its undo window, as a delete does.
func parkMountedApp(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("load web: %v", err)
	}
	snap, err := json.Marshal(svc)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if err := db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "web", Snapshot: string(snap), DeletedAt: time.Now()}); err != nil {
		t.Fatalf("park: %v", err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func projectHoldsRunKey(t *testing.T, db *store.DB) bool {
	t.Helper()
	vars, err := db.ListProjectEnvVarsDetailed(context.Background(), "proj_s")
	if err != nil {
		t.Fatalf("list project env: %v", err)
	}
	return slices.ContainsFunc(vars, func(v store.SharedEnvVar) bool { return v.Key == "NODE_OPTIONS" })
}

// The gate must look at the apps when the write happens, not when the request started.
func TestSharedRunKeys_HeldBodyIsCheckedAtWrite(t *testing.T) {
	for name, tc := range map[string]struct{ path, head, tail string }{
		"secret": {"/api/v1/projects/proj_s/env/secrets/NODE_OPTIONS", `{"value":`, `"--require /tmp/x.js"}`},
		"plain":  {"/api/v1/projects/proj_s/env", `{"NODE_OPTIONS":`, `"--require /tmp/x.js"}`},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouterWithSecrets(t, &fakeSecretSetter{})
			token := seedMountedProjectApp(t, db, []string{AbilityRead, AbilityWrite})
			parkMountedApp(t, db)

			pr, pw := io.Pipe()
			req := httptest.NewRequest(http.MethodPut, tc.path, pr)
			req.Header.Set("Authorization", "Bearer "+token)
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				rec := serve(rt, req)
				_ = pr.Close()
				done <- rec
			}()
			// Returns once the handler is reading, so the request is past its early checks.
			if _, err := io.WriteString(pw, tc.head); err != nil {
				t.Fatalf("send first half: %v", err)
			}
			if rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`, token)); rec.Code != http.StatusOK {
				t.Fatalf("restore = %d: %s", rec.Code, rec.Body.String())
			}
			if _, err := io.WriteString(pw, tc.tail); err != nil {
				t.Fatalf("send second half: %v", err)
			}
			_ = pw.Close()
			if rec := <-done; rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
			}
			if projectHoldsRunKey(t, db) {
				t.Fatal("the key was stored beside a host mount")
			}
		})
	}
}

// Whichever of the two requests comes first, the other one is refused.
func TestSharedRunKeys_NeverMeetAJoiningMount(t *testing.T) {
	const rounds = 12
	for name, tc := range map[string]struct {
		parked bool
		join   func(token string) *http.Request
		key    string
	}{
		"restore": {true, func(tok string) *http.Request {
			return bearerRequest(http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`, tok)
		}, "/api/v1/projects/proj_s/env/secrets/NODE_OPTIONS"},
		"project move": {false, func(tok string) *http.Request {
			return bearerRequest(http.MethodPut, "/api/v1/apps/web/project", `{"project_id":"proj_s"}`, tok)
		}, "/api/v1/projects/proj_s/env/secrets/NODE_OPTIONS"},
		"bulk project move": {false, func(tok string) *http.Request {
			return bearerRequest(http.MethodPost, "/api/v1/apps/bulk", `{"action":"move-to-project","names":["web"],"value":"proj_s"}`, tok)
		}, "/api/v1/projects/proj_s/env/secrets/NODE_OPTIONS"},
	} {
		t.Run(name, func(t *testing.T) {
			for range rounds {
				rt, db := newTestRouterWithSecrets(t, &fakeSecretSetter{})
				var token string
				if tc.parked {
					token = seedMountedProjectApp(t, db, []string{AbilityRead, AbilityWrite})
					parkMountedApp(t, db)
				} else {
					seedScopeProject(t, db)
					token = bindMountApp(t, db, []string{AbilityRead, AbilityWrite})
				}
				var wg sync.WaitGroup
				start := make(chan struct{})
				var joined, set *httptest.ResponseRecorder
				wg.Add(2)
				go func() { defer wg.Done(); <-start; joined = serve(rt, tc.join(token)) }()
				go func() {
					defer wg.Done()
					<-start
					set = serve(rt, bearerRequest(http.MethodPut, tc.key, runKeyValue, token))
				}()
				close(start)
				wg.Wait()

				svc, err := db.GetDesiredService(context.Background(), "web")
				in := err == nil && svc.ProjectID == "proj_s"
				held := projectHoldsRunKey(t, db)
				if in == held {
					t.Fatalf("mount joined = %v, key stored = %v, want exactly one (join %d: %s, set %d: %s)", in, held, joined.Code, joined.Body.String(), set.Code, set.Body.String())
				}
			}
		})
	}
}

func TestDeleteEnvironment_MovingMountsBesideRunKeysNeedsRoot(t *testing.T) {
	for name, tc := range map[string]struct {
		abilities []string
		moved     bool
	}{
		"writer": {[]string{AbilityRead, AbilityWrite}, false},
		"root":   {[]string{AbilityRoot}, true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			ctx := context.Background()
			token := seedMountedProjectApp(t, db, tc.abilities)
			if err := db.SetServiceEnvironment(ctx, "web", "env_strict"); err != nil {
				t.Fatalf("tag web: %v", err)
			}
			if err := db.SetEnvironmentEnvVars(ctx, "env_relaxed", map[string]string{"NODE_OPTIONS": "x"}); err != nil {
				t.Fatalf("seed env: %v", err)
			}
			rec := serve(rt, bearerRequest(http.MethodDelete, "/api/v1/environments/env_strict?move_to=env_relaxed", "", token))
			if (rec.Code == http.StatusForbidden) == tc.moved {
				t.Fatalf("status = %d, want moved = %v: %s", rec.Code, tc.moved, rec.Body.String())
			}
			svc, err := db.GetDesiredService(ctx, "web")
			if err != nil || (svc.EnvironmentID == "env_relaxed") != tc.moved {
				t.Fatalf("app = %+v, err = %v, want moved = %v", svc, err, tc.moved)
			}
		})
	}
}

// A rotation marks its key again, so a key removed while the body was held must not come back.
func TestRotateSharedRunKey_HeldBodyIsCheckedAtWrite(t *testing.T) {
	rt, db, mgr, _, _ := newSharedRotationRig(t, "")
	ctx := context.Background()
	token := seedMountedProjectApp(t, db, []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	parkMountedApp(t, db)
	keyPath := "/api/v1/projects/proj_s/env/secrets/NODE_OPTIONS"
	if rec := serve(rt, bearerRequest(http.MethodPut, keyPath, `{"value":"--max-old-space-size=512"}`, token)); rec.Code != http.StatusNoContent {
		t.Fatalf("set = %d: %s", rec.Code, rec.Body.String())
	}

	pr, pw := io.Pipe()
	req := httptest.NewRequest(http.MethodPost, keyPath+"/rotate", pr)
	req.ContentLength = -1
	req.Header.Set("Authorization", "Bearer "+token)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := serve(rt, req)
		_ = pr.Close()
		done <- rec
	}()
	if _, err := io.WriteString(pw, `{"value":`); err != nil {
		t.Fatalf("send first half: %v", err)
	}
	if rec := serve(rt, bearerRequest(http.MethodDelete, keyPath, "", token)); rec.Code != http.StatusNoContent {
		t.Fatalf("remove key = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`, token)); rec.Code != http.StatusOK {
		t.Fatalf("restore = %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := io.WriteString(pw, `"--require /tmp/x.js"}`); err != nil {
		t.Fatalf("send second half: %v", err)
	}
	_ = pw.Close()
	if rec := <-done; rec.Code != http.StatusForbidden {
		t.Fatalf("rotate = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if v, _ := mgr.Resolve(ctx, store.ProjectEnvSecretsKey("proj_s"), "NODE_OPTIONS"); projectHoldsRunKey(t, db) || v == "--require /tmp/x.js" {
		t.Fatal("the rotation stored the key beside a host mount")
	}
}

// The engine can wait after the handler's check, so the write asks the caller's gate again.
func TestSharedSetValue_AsksTheCallersGate(t *testing.T) {
	rt, db, _, _, _ := newSharedRotationRig(t, "")
	seedScopeProject(t, db)
	asked := ""
	ctx := context.WithValue(context.Background(), rotationGateKey{}, rotationGate(func(key string) (func(), bool) {
		asked = key
		return nil, false
	}))
	if err := (rotationBackend{rt: rt}).sharedSetValue(ctx, sharedPolicyName(sharedKindProject, "proj_s"), "NODE_OPTIONS", "x"); err == nil || asked != "NODE_OPTIONS" {
		t.Fatalf("err = %v, asked = %q, want a refusal for the key", err, asked)
	}
	if projectHoldsRunKey(t, db) {
		t.Fatal("a refused write stored the key")
	}
}

func TestGitHubMintMaskOwner_IsPerInstallation(t *testing.T) {
	if githubMintMaskOwner(7) == githubMintMaskOwner(8) {
		t.Fatal("two installations share one mask owner")
	}
}
