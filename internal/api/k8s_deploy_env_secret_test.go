package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestK8sDeployEnvAsSecret(t *testing.T) {
	kube, k := startDeployKube(t, nil)
	do, _ := newDeployEnv(t, kube, map[string]string{"APP_K8S_ENV_AS_SECRET": "true"})
	body := `{"app":"web","image":"nginx:1","port":80,"env":{"TOKEN":"s3cret-value"}}`
	rec := do("POST", k8sClustersPath+"/dev/deployments", body)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "Secret/web-env") {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "s3cret-value") {
		t.Fatal("env value returned by the API")
	}
	for path, obj := range k.patches {
		isSecret := strings.HasSuffix(path, "/secrets/web-env")
		if !isSecret && strings.Contains(obj, "s3cret-value") {
			t.Fatalf("env value reached %s", path)
		}
		if isSecret && strings.Contains(obj, "s3cret-value") {
			t.Fatal("secret data must be base64")
		}
	}
	if !strings.Contains(k.patches["/apis/apps/v1/namespaces/levelrail-managed/deployments/web"], "envFrom") {
		t.Fatal("deployment does not read the secret with envFrom")
	}
}

func TestK8sDeployProbeAndResources(t *testing.T) {
	kube, k := startDeployKube(t, nil)
	do, _ := newDeployEnv(t, kube, nil)
	ok := `{"app":"web","image":"nginx:1","port":80,"readiness_path":"/healthz","cpu_limit":"1","memory_limit":"1Gi"}`
	if rec := do("POST", k8sClustersPath+"/dev/deployments", ok); rec.Code != http.StatusCreated {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
	}
	dep := k.patches["/apis/apps/v1/namespaces/levelrail-managed/deployments/web"]
	if !strings.Contains(dep, "readinessProbe") || !strings.Contains(dep, "/healthz") {
		t.Fatalf("probe missing: %s", dep)
	}
	for _, bad := range []string{
		`"readiness_path":"healthz"`, `"readiness_path":"/a?b=1"`, `"cpu_limit":"64"`,
		`"memory_limit":"1Ti"`, `"cpu_request":"2","cpu_limit":"1"`, `"cpu_limit":"2Gi"`,
	} {
		b := `{"app":"x","image":"nginx:1","port":80,` + bad + `}`
		if rec := do("POST", k8sClustersPath+"/dev/deployments", b); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d", bad, rec.Code)
		}
	}
}
