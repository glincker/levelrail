package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

var errReadDown = errors.New("read unavailable")

type failingPolicyCount struct{ LogArchiveStore }

func (failingPolicyCount) CountLogArchivePoliciesForTarget(context.Context, string) (int, error) {
	return 0, errReadDown
}

type failingTargetLoad struct{ BackupTargetStore }

func (failingTargetLoad) GetBackupTarget(context.Context, string) (store.BackupTarget, error) {
	return store.BackupTarget{}, errReadDown
}

// failingUserLoad breaks one user's load, so the caller still signs in.
type failingUserLoad struct {
	AuthStore
	id string
}

func (f failingUserLoad) GetUserByID(ctx context.Context, id string) (*store.User, error) {
	if id == f.id {
		return nil, errReadDown
	}
	return f.AuthStore.GetUserByID(ctx, id)
}

func TestStorageDestinationDelete_FailedReadKeepsIt(t *testing.T) {
	for name, breakRead := range map[string]func(*storageEnv){
		"policy count": func(e *storageEnv) { e.rt.storage.Archive = failingPolicyCount{e.rt.storage.Archive} },
		"target load":  func(e *storageEnv) { e.rt.backupTargets = failingTargetLoad{e.rt.backupTargets} },
	} {
		t.Run(name, func(t *testing.T) {
			e := newStorageEnv(t)
			d := e.createDestination(t, "")
			breakRead(e)
			rec := e.do(t, http.MethodDelete, "/api/v1/storage/destinations/"+d.ID, "")
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("delete = %d %s, want 500", rec.Code, rec.Body.String())
			}
			if _, err := e.db.GetBackupTarget(context.Background(), d.ID); err != nil {
				t.Fatalf("destination gone: %v", err)
			}
		})
	}
}

func TestDeleteUser_FailedLoadKeepsUser(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	victim := storeUserForTest(t, db, "victim@example.com")
	rt.auth = failingUserLoad{AuthStore: rt.auth, id: victim.ID}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/users/"+victim.ID, ""))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete = %d %s, want 500", rec.Code, rec.Body.String())
	}
	if _, err := db.GetUserByID(context.Background(), victim.ID); err != nil {
		t.Fatalf("user gone: %v", err)
	}
}

func TestDeleteApp_FailedReadKeepsApp(t *testing.T) {
	for name, breakRead := range map[string]func(*Router, *store.DB){
		"app load":        func(rt *Router, _ *store.DB) { rt.apps = lookupFailingApps{AppStore: rt.apps} },
		"retained copies": func(rt *Router, db *store.DB) { rt.deployAttempts = failingDeployURLs{db} },
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			breakRead(rt, db)

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web", ""))
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("delete = %d %s, want 500", rec.Code, rec.Body.String())
			}
			if _, err := db.GetDesiredService(context.Background(), "web"); err != nil {
				t.Fatalf("app gone: %v", err)
			}
		})
	}
}

type failingGroupLoad struct{ AppGroupLister }

func (failingGroupLoad) GetApp(context.Context, string) (store.App, error) {
	return store.App{}, errReadDown
}

type failingK8sTarget struct{ *store.DB }

func (failingK8sTarget) GetAppK8sTarget(context.Context, string) (store.AppK8sTarget, error) {
	return store.AppK8sTarget{}, errReadDown
}

func TestDeleteApp_FailedReadOfGroupOrTargetKeepsApp(t *testing.T) {
	for name, breakRead := range map[string]func(*Router, *store.DB){
		"app group":  func(rt *Router, _ *store.DB) { rt.appGroups = failingGroupLoad{rt.appGroups} },
		"k8s target": func(rt *Router, db *store.DB) { rt.apps = failingK8sTarget{db} },
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			if _, err := rt.ensureAppLinked(context.Background(), "web", "web"); err != nil {
				t.Fatal(err)
			}
			breakRead(rt, db)

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web", ""))
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("delete = %d %s, want 500", rec.Code, rec.Body.String())
			}
			if _, err := db.GetDesiredService(context.Background(), "web"); err != nil {
				t.Fatalf("app gone: %v", err)
			}
		})
	}
}

func TestClusterApp_BulkAndComposeDeleteKeepIt(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	if _, err := rt.ensureAppLinked(context.Background(), "web", "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppK8sTarget(context.Background(), store.AppK8sTarget{App: "web", Cluster: "dev", Namespace: "default"}); err != nil {
		t.Fatal(err)
	}

	_, resp := bulkCall(t, rt, cookie, `{"action":"delete","names":["web"],"confirm_names":["web"]}`)
	if got := bulkStatuses(resp)["web"]; got != bulkStatusSkipped {
		t.Fatalf("bulk delete status = %q, want skipped", got)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web/compose", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("compose down = %d %s, want 409", rec.Code, rec.Body.String())
	}
	// Cascade, expiry and sandbox teardown all go through deleteApp.
	if _, err := rt.deleteApp(context.Background(), "web"); !errors.Is(err, errAppOnCluster) {
		t.Fatalf("deleteApp = %v, want errAppOnCluster", err)
	}
	if _, err := db.GetDesiredService(context.Background(), "web"); err != nil {
		t.Fatalf("app gone: %v", err)
	}
}

// laterEnvReadFails lets the access check and default lookup pass and fails the approval check after them.
type laterEnvReadFails struct {
	*store.DB
	reads *int
}

func (f laterEnvReadFails) GetEnvironment(ctx context.Context, id string) (store.Environment, error) {
	*f.reads++
	if *f.reads > 2 {
		return store.Environment{}, errReadDown
	}
	return f.DB.GetEnvironment(ctx, id)
}

func TestAppTargetCreate_FailedReadOfEnvironmentRefuses(t *testing.T) {
	kube, k := startDeployKube(t, nil)
	var rt *Router
	do, db := newDeployEnv(t, kube, map[string]string{"APP_K8S_APP_TARGET_ENABLED": "true"}, func(r *Router) { rt = r })
	at := "2026-10-01T00:00:00Z"
	if err := db.SaveProject(context.Background(), store.Project{ID: "p1", Name: "shop", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDefaultEnvironment(context.Background(), store.Environment{ID: "e1", ProjectID: "p1", Name: "dev", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	rt.environments = laterEnvReadFails{DB: db, reads: new(int)}

	rec := do("POST", "/api/v1/apps", strings.Replace(targetAppBody, `"port":80`, `"port":80,"project_id":"p1"`, 1))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("create = %d %s, want 500", rec.Code, rec.Body.String())
	}
	if len(k.patches) != 0 {
		t.Fatal("a refused create must not reach the cluster")
	}
}
