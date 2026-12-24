package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/store"
)

const targetAppBody = `{"name":"whoami","image":"traefik/whoami:v1.10","port":80,"target":{"kind":"kubernetes","cluster":"dev"}}`

func TestAppTargetRefusedWhenOff(t *testing.T) {
	kube, k := startDeployKube(t, nil)
	do, _ := newDeployEnv(t, kube, map[string]string{"APP_K8S_APP_TARGET_ENABLED": "false"})
	rec := do("POST", "/api/v1/apps", targetAppBody)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "k8s_app_target_disabled") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if len(k.patches) != 0 {
		t.Fatal("a refused create must not reach the cluster")
	}
}

// A cluster app is checked by the same signature policy before anything reaches the cluster.
func TestAppTargetRefusedUnderSignatureEnforce(t *testing.T) {
	kube, k := startDeployKube(t, nil)
	gate := imagesig.Gate{
		GlobalMode: func(context.Context) string { return imagesig.ModeEnforce },
		Registry: func(string, *docker.RegistryAuth, time.Duration) (imagesig.Registry, error) {
			return nil, errors.New("registry down")
		},
	}
	do, db := newDeployEnv(t, kube, map[string]string{"APP_K8S_APP_TARGET_ENABLED": "true"}, WithImageSignatureGate(gate))
	rec := do("POST", "/api/v1/apps", targetAppBody)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "signature enforcement") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if len(k.patches) != 0 {
		t.Fatal("a refused create must not reach the cluster")
	}
	if _, err := db.GetDesiredService(context.Background(), "whoami"); err == nil {
		t.Fatal("a refused create must not save the app")
	}
}

func TestAppTargetCreateListUpdateDelete(t *testing.T) {
	kube, k := startDeployKube(t, nil)
	do, db := newDeployEnv(t, kube, map[string]string{"APP_K8S_APP_TARGET_ENABLED": "true"})

	if rec := do("POST", "/api/v1/apps", strings.Replace(targetAppBody, `"dev"`, `"nope"`, 1)); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "k8s_app_target_cluster_unknown") {
		t.Fatalf("unknown cluster = %d %s", rec.Code, rec.Body.String())
	}
	rec := do("POST", "/api/v1/apps", targetAppBody)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"cluster":"dev"`) || !strings.Contains(rec.Body.String(), `"kind":"kubernetes"`) {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := k.patches["/apis/apps/v1/namespaces/levelrail-managed/deployments/whoami"]; !ok {
		t.Fatal("create did not apply the Deployment through the cluster path")
	}
	svc, err := db.GetDesiredService(t.Context(), "whoami")
	if err != nil || !svc.Suspended {
		t.Fatalf("cluster app must stay suspended locally: %+v %v", svc, err)
	}
	if rec := do("GET", "/api/v1/apps", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"target":{"kind":"kubernetes","cluster":"dev"`) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("POST", "/api/v1/apps/whoami/start", ""); rec.Code != http.StatusConflict {
		t.Fatalf("start = %d, want 409", rec.Code)
	}
	upd := `{"image":"traefik/whoami:v1.11","port":80,"target":{"cluster":"other"}}`
	if rec := do("PUT", "/api/v1/apps/whoami", upd); rec.Code != http.StatusConflict {
		t.Fatalf("moving the target = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/v1/apps/whoami", `{"image":"traefik/whoami:v1.11","port":80}`); rec.Code != http.StatusOK {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("DELETE", "/api/v1/apps/whoami", ""); rec.Code >= 300 {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetAppK8sTarget(t.Context(), "whoami"); err == nil {
		t.Fatal("target row survived the delete")
	}
}

// denySecApps attaches a write deny on app:sec-* to every existing user.
func denySecApps(t *testing.T, db *store.DB) {
	t.Helper()
	users, err := db.ListUsers(t.Context())
	if err != nil || len(users) == 0 {
		t.Fatalf("list users: %v (%d)", err, len(users))
	}
	for i, u := range users {
		attachTestPolicy(t, db, "deny-sec-"+strconv.Itoa(i), "Deny", AbilityWrite, "app:sec-*", store.PrincipalTypeUser, u.ID)
	}
}

func TestAppTargetCreateHonorsDenyRuleOnNewName(t *testing.T) {
	kube, _ := startDeployKube(t, nil)
	do, db := newDeployEnv(t, kube, map[string]string{"APP_K8S_APP_TARGET_ENABLED": "true"})
	denySecApps(t, db)

	body := strings.Replace(targetAppBody, `"whoami"`, `"sec-web"`, 1)
	rec := do("POST", "/api/v1/apps", body)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "an access rule denies creating an app named sec-web") {
		t.Fatalf("create = %d %s, want 403 deny", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(t.Context(), "sec-web"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("app row exists after a refused create: %v", err)
	}
}

func TestK8sTargetDeployRequestRefusesRegistryLogin(t *testing.T) {
	_, msg := k8sTargetDeployRequest(appResource{Name: "web", Image: "nginx:1", Port: 80, RegistryCredential: "ghcr"}, "default")
	if !strings.Contains(msg, "registry login") {
		t.Fatalf("msg = %q, want the registry login refusal", msg)
	}
	if _, msg := k8sTargetDeployRequest(appResource{Name: "web", Image: "nginx:1", Port: 80}, "default"); msg != "" {
		t.Fatalf("plain app refused: %q", msg)
	}
}
