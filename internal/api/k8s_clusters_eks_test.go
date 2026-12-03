package api

import (
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestEksConnectGateStoresSealedAndSignsTokens(t *testing.T) {
	var mu sync.Mutex
	var auths []string
	kube := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"status":{"resourceRules":[{"verbs":["get"],"apiGroups":[""],"resources":["pods"]}]}}`))
	}))
	defer kube.Close()
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kube.Certificate().Raw}))

	db := openTestDB(t)
	sec := &fakeK8sSecrets{vals: map[string]string{}}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(sec))
	eksOn, anyHost := false, false
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) {
		switch k {
		case "APP_K8S_CLUSTERS_ENABLED", "APP_K8S_ALLOW_PRIVATE_API":
			return "true", true
		case "APP_K8S_EKS_ENABLED":
			return strconv.FormatBool(eksOn), true
		case "APP_K8S_EKS_ANY_SERVER_HOST":
			return "true", anyHost
		}
		return "", false
	})
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	const secret = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY" //nolint:gosec // fixture
	raw, _ := json.Marshal(map[string]any{
		"name": "eks1", "auth": "aws_eks", "server": kube.URL, "ca": ca,
		"eks": map[string]string{"region": "eu-west-1", "cluster_name": "prod", "access_key_id": "AKIAIOSFODNN7EXAMPLE", "secret_access_key": secret}, //nolint:gosec // AWS documented example key
	})
	if rec := do("POST", k8sClustersPath, string(raw)); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "k8s_eks_disabled") {
		t.Fatalf("eks off = %d %s", rec.Code, rec.Body.String())
	}
	eksOn = true
	if rec := do("POST", k8sClustersPath, string(raw)); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "eks.amazonaws.com") {
		t.Fatalf("foreign host = %d %s", rec.Code, rec.Body.String())
	}
	anyHost = true
	rec := do("POST", k8sClustersPath, string(raw))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"auth_mode":"aws_eks"`) {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body.String())
	}
	if sec.vals["k8s-cluster/eks1|aws_secret"] != secret {
		t.Fatal("secret key was not stored sealed")
	}
	for _, path := range []string{k8sClustersPath, k8sClustersPath + "/eks1"} {
		got := do("GET", path, "").Body.String()
		if strings.Contains(got, secret) || strings.Contains(got, "AKIAIOSFODNN7EXAMPLE") {
			t.Fatalf("GET %s leaks credentials: %s", path, got)
		}
	}
	if rec := do("POST", k8sClustersPath+"/eks1/test", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("test = %d %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	last := auths[len(auths)-1]
	mu.Unlock()
	if !strings.HasPrefix(last, "Bearer k8s-aws-v1.") {
		t.Fatalf("api server saw %q", last)
	}
	bad := strings.Replace(string(raw), "AKIAIOSFODNN7EXAMPLE", "short", 1)
	if rec := do("POST", k8sClustersPath, strings.Replace(bad, "eks1", "eks2", 1)); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("bad key = %d %s", rec.Code, rec.Body.String())
	}
	eksOn = false
	if rec := do("POST", k8sClustersPath+"/eks1/test", ""); !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("test with eks off = %d %s", rec.Code, rec.Body.String())
	}
}
