package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploycontext"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestContextSizing_MergesPerFieldAndReclamps(t *testing.T) {
	t.Setenv(envPreviewMaxReplicas, "2")
	svc := spec.Service{Resources: &spec.Resources{Memory: "128Mi", CPU: 0.2, SwapMemory: "256Mi"}, Autoscale: &spec.Autoscale{}}
	contexts := map[string]deploycontext.Config{
		deploycontext.DeployPreview: {Replicas: 9, Memory: "8Gi"},
		"branch:feat/*":             {CPU: 0.1},
	}
	applyContextConfig(&svc, deploycontext.DeployPreview, "feat/x", contexts)
	reclampPreview(&svc, store.PreviewAppSettings{MemoryLimit: "512Mi", CPULimit: 0.5})
	if svc.Replicas != 2 || svc.Autoscale != nil {
		t.Fatalf("replicas = %d, autoscale = %v", svc.Replicas, svc.Autoscale)
	}
	if svc.Resources.Memory != "512Mi" || svc.Resources.CPU != 0.1 || svc.Resources.SwapMemory != "" {
		t.Fatalf("resources = %+v", *svc.Resources)
	}
}

func TestContextSizing_PerNodeIgnoresReplicas(t *testing.T) {
	svc := spec.Service{Workload: spec.WorkloadPerNode}
	applyContextConfig(&svc, deploycontext.DeployPreview, "x", map[string]deploycontext.Config{deploycontext.DeployPreview: {Replicas: 2}})
	if svc.Replicas != 0 {
		t.Fatalf("replicas = %d", svc.Replicas)
	}
}

func TestSetAppContext_Sizing(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	for _, body := range []string{
		`{"context":"deploy-preview","replicas":-1}`,
		`{"context":"deploy-preview","replicas":1000}`,
		`{"context":"deploy-preview","memory":"lots"}`,
		`{"context":"deploy-preview","cpu":-0.5}`,
	} {
		if rec := ctxDo(t, rt, http.MethodPut, "/api/v1/apps/web/contexts", body, cookie); rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT %s = %d, want 400 (%s)", body, rec.Code, rec.Body.String())
		}
	}
	ok := `{"context":"deploy-preview","replicas":2,"memory":"64Mi","cpu":0.1}`
	if rec := ctxDo(t, rt, http.MethodPut, "/api/v1/apps/web/contexts", ok, cookie); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d (%s)", rec.Code, rec.Body.String())
	}
	rec := ctxDo(t, rt, http.MethodGet, "/api/v1/apps/web/effective-config?context=deploy-preview", "", cookie)
	for _, want := range []string{`"replicas":{"value":"2","source":"context"}`, `"memory":{"value":"64Mi","source":"context"}`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("effective config missing %s: %s", want, rec.Body.String())
		}
	}
}
