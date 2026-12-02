package api

import (
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestK8sListWorkloads(t *testing.T) {
	var mu sync.Mutex
	var last url.URL
	forbid := false
	kube := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectrulesreviews":
			_, _ = w.Write([]byte(`{"status":{"resourceRules":[{"verbs":["get"],"apiGroups":[""],"resources":["pods"]}]}}`))
		case strings.HasSuffix(r.URL.Path, "/deployments"):
			mu.Lock()
			last = *r.URL
			f := forbid
			mu.Unlock()
			if f {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"SERVER_BODY_LEAK"}`))
				return
			}
			_, _ = w.Write([]byte(`{"metadata":{"continue":"next1"},"items":[{"metadata":{"name":"web","namespace":"shop"},
				"spec":{"template":{"spec":{"containers":[{"image":"nginx:1","env":[{"name":"P","value":"ENV_LEAK"}]}]}}},"status":{"readyReplicas":1}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer kube.Close()
	record := func() *url.URL { mu.Lock(); defer mu.Unlock(); u := last; return &u }
	caB64 := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kube.Certificate().Raw}))

	db := openTestDB(t)
	sec := &fakeK8sSecrets{vals: map[string]string{}}
	newRT := func(enabled bool) *Router {
		rt := NewRouter(discardLogger(), testBrand(), db, WithNodeProviderSecrets(sec))
		rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) {
			switch {
			case k == "APP_K8S_CLUSTERS_ENABLED" && enabled, k == "APP_K8S_ALLOW_PRIVATE_API":
				return "true", true
			case k == "APP_K8S_CLUSTERS_ENABLED":
				return "false", true
			case k == "APP_K8S_WORKLOADS_PAGE_SIZE":
				return "20", true
			}
			return "", false
		})
		return rt
	}
	rt := newRT(true)
	cookie := loginTestSession(t, rt, db)
	do := func(rt *Router, c *http.Cookie, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, c, "GET", path, ""))
		return rec
	}
	raw, _ := json.Marshal(map[string]string{"name": "dev", "kubeconfig": k8sTestConfig(kube.URL, caB64, "    token: tkn-wl-1")})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, "POST", k8sClustersPath, string(raw)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body.String())
	}

	rec = do(rt, cookie, k8sClustersPath+"/dev/workloads?limit=999&continue=abc")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Workloads []map[string]any `json:"workloads"`
		Truncated bool             `json:"truncated"`
		Continue  string           `json:"continue"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Truncated || body.Continue != "next1" || len(body.Workloads) != 1 || body.Workloads[0]["desired_replicas"] != float64(1) {
		t.Fatalf("body %s", rec.Body.String())
	}
	if len(body.Workloads[0]) != 6 || strings.Contains(rec.Body.String(), "ENV_LEAK") {
		t.Fatalf("unexpected fields %s", rec.Body.String())
	}
	if q := record().Query(); q.Get("limit") != "20" || q.Get("continue") != "abc" || record().Path != "/apis/apps/v1/deployments" {
		t.Fatalf("clamp or passthrough: %v", record().String())
	}
	if rec := do(rt, cookie, k8sClustersPath+"/dev/workloads?namespace=shop"); rec.Code != http.StatusOK || record().Path != "/apis/apps/v1/namespaces/shop/deployments" || record().Query().Get("limit") != "20" {
		t.Fatalf("namespace = %d %s", rec.Code, record().String())
	}
	for _, bad := range []string{"?limit=0", "?limit=x", "?namespace=Bad_NS"} {
		if rec := do(rt, cookie, k8sClustersPath+"/dev/workloads"+bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", bad, rec.Code)
		}
	}

	mu.Lock()
	forbid = true
	mu.Unlock()
	rec = do(rt, cookie, k8sClustersPath+"/dev/workloads")
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "SERVER_BODY_LEAK") || !strings.Contains(rec.Body.String(), "refused") ||
		!strings.Contains(rec.Body.String(), "workloads ClusterRole from clusters rbac --workloads") || strings.Contains(rec.Body.String(), "--cluster-read") {
		t.Fatalf("forbidden = %d %s", rec.Code, rec.Body.String())
	}

	reader := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead}).ID)
	if rec := do(rt, reader, k8sClustersPath+"/dev/workloads"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root = %d, want 403", rec.Code)
	}
	off := newRT(false)
	if rec := do(off, cookie, k8sClustersPath+"/dev/workloads"); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "k8s.clusters_enabled") {
		t.Fatalf("feature off = %d %s", rec.Code, rec.Body.String())
	}
}
