package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const rolloutRS = `{"items":[
{"metadata":{"annotations":{"deployment.kubernetes.io/revision":"1"},"creationTimestamp":"2026-11-01T00:00:00Z","ownerReferences":[{"kind":"Deployment","name":"whoami"}]},"spec":{"template":{"spec":{"containers":[{"name":"whoami","image":"traefik/whoami:v1"}]}}},"status":{}},
{"metadata":{"annotations":{"deployment.kubernetes.io/revision":"2"},"creationTimestamp":"2026-11-02T00:00:00Z","ownerReferences":[{"kind":"Deployment","name":"whoami"}]},"spec":{"template":{"spec":{"containers":[{"name":"whoami","image":"traefik/whoami:v2"}]}}},"status":{"readyReplicas":1}}]}`

func startRolloutKube(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var patches []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		p := r.URL.Path
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(p, "/selfsubjectrulesreviews"):
			_, _ = w.Write([]byte(`{"status":{"resourceRules":[{"verbs":["get"],"apiGroups":[""],"resources":["pods"]}]}}`))
		case r.Method == http.MethodPatch:
			patches = append(patches, p)
			_, _ = w.Write([]byte(`{}`))
		case strings.HasSuffix(p, "/deployments/whoami"):
			_, _ = w.Write([]byte(`{"metadata":{` + logsInstLbl + `,"annotations":{"deployment.kubernetes.io/revision":"2"}}}`))
		case strings.HasSuffix(p, "/replicasets"):
			_, _ = w.Write([]byte(rolloutRS))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &patches
}

func TestK8sRolloutHistoryAndUndo(t *testing.T) {
	kube, patches := startRolloutKube(t)
	do, db := newDeployEnv(t, kube, nil)
	seedLogsRow(t, db)
	rec := do("GET", k8sClustersPath+"/dev/deployments/whoami/rollout/history", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ready_replicas":1`) || !strings.Contains(rec.Body.String(), `"current":true`) {
		t.Fatalf("history = %d %s", rec.Code, rec.Body.String())
	}
	rec = do("POST", k8sClustersPath+"/dev/deployments/whoami/rollout/undo", `{"revision":1}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"image":"traefik/whoami:v1"`) || len(*patches) != 1 {
		t.Fatalf("undo = %d %s patches=%v", rec.Code, rec.Body.String(), *patches)
	}
	rec = do("POST", k8sClustersPath+"/dev/deployments/whoami/rollout/undo", `{"revision":5}`)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "k8s_revision_gone") {
		t.Fatalf("gone = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("POST", k8sClustersPath+"/dev/deployments/whoami/rollout/undo", `{"revision":2}`); rec.Code != http.StatusConflict {
		t.Fatalf("current = %d", rec.Code)
	}
	if rec := do("POST", k8sClustersPath+"/dev/deployments/whoami/rollout/undo", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no revision = %d", rec.Code)
	}
}

func TestK8sRolloutUndoUnknownClusterIs404(t *testing.T) {
	kube, _ := startRolloutKube(t)
	do, _ := newDeployEnv(t, kube, nil)
	if rec := do("POST", k8sClustersPath+"/ghost/deployments/whoami/rollout/undo", `{"revision":1}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing cluster = %d", rec.Code)
	}
}
