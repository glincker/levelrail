package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestK8sLocalKindRefusedUnlessSettingOn(t *testing.T) {
	e := newK8sEnv(t, false, true)
	off := NewRouter(discardLogger(), testBrand(), e.db, WithNodeProviderSecrets(e.sec))
	off.runtimeSettings = runtimesettings.New(e.db, func(k string) (string, bool) {
		return "true", k == "APP_K8S_CLUSTERS_ENABLED"
	})
	rec := e.connectKind(off, "local")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"k8s_local_clusters_disabled"`) {
		t.Fatalf("local while off = %d %s, want 403 with stable code", rec.Code, rec.Body.String())
	}
	if rec := e.connectKind(e.rt, "local"); rec.Code != http.StatusCreated {
		t.Fatalf("local while on = %d %s", rec.Code, rec.Body.String())
	}
}

func TestK8sClusterRoutesRootOnlyForLocalKind(t *testing.T) {
	e := newK8sEnv(t, false, true)
	if rec := e.connectKind(e.rt, "local"); rec.Code != http.StatusCreated {
		t.Fatalf("seed local = %d %s", rec.Code, rec.Body.String())
	}
	plain := seedMatrixToken(t, e.db, "tok_k8s_deploy", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive})
	for _, c := range []struct{ method, path, body string }{
		{"GET", k8sClustersPath, ""},
		{"GET", k8sClustersPath + "/dev", ""},
		{"GET", k8sClustersPath + "/dev/health", ""},
		{"POST", k8sClustersPath + "/dev/test", ""},
		{"POST", k8sClustersPath, `{"name":"x","kind":"local","server":"https://127.0.0.1:6443","token":"t"}`},
		{"DELETE", k8sClustersPath + "/dev", ""},
	} {
		rec := rootTokenRequest(e.rt, plain, c.method, c.path, c.body, t)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s with non-root token = %d, want 403", c.method, c.path, rec.Code)
		}
	}
}
