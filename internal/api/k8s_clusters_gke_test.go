package api

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestGkeConnectGateRefusals(t *testing.T) {
	kube := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":{"resourceRules":[{"verbs":["get"],"apiGroups":[""],"resources":["pods"]}]}}`))
	}))
	defer kube.Close()
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kube.Certificate().Raw}))
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(rk)
	priv := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	keyJSON, _ := json.Marshal(map[string]string{ //nolint:gosec // generated fixture key
		"type": "service_account", "client_email": "lr@p.iam.gserviceaccount.com", "private_key": priv,
		"token_uri": "https://oauth2.googleapis.com/token", "client_id": "123",
	})

	db := openTestDB(t)
	sec := &fakeK8sSecrets{vals: map[string]string{}}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(sec))
	gkeOn, anyHost := false, false
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) {
		switch k {
		case "APP_K8S_CLUSTERS_ENABLED", "APP_K8S_ALLOW_PRIVATE_API":
			return "true", true
		case "APP_K8S_GKE_ENABLED":
			return strconv.FormatBool(gkeOn), true
		case "APP_K8S_GKE_ANY_SERVER_HOST":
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
	// Minting needs the Google token endpoint, which is covered in k8sconn; here only the gates run.
	raw, _ := json.Marshal(map[string]any{
		"name": "gke1", "auth": "gcp_gke", "server": kube.URL, "ca": ca,
		"gke": map[string]string{"service_account_key": string(keyJSON)},
	})
	if rec := do("POST", k8sClustersPath, string(raw)); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "k8s_gke_disabled") {
		t.Fatalf("gke off = %d %s", rec.Code, rec.Body.String())
	}
	gkeOn = true
	bad, _ := json.Marshal(map[string]any{
		"name": "gke2", "auth": "gcp_gke", "server": kube.URL, "ca": ca,
		"gke": map[string]string{"service_account_key": strings.Replace(string(keyJSON), "oauth2.googleapis.com", "evil.example", 1)},
	})
	if rec := do("POST", k8sClustersPath, string(bad)); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "PRIVATE") {
		t.Fatalf("foreign token_uri = %d %s", rec.Code, rec.Body.String())
	}
	foreign := strings.Replace(string(raw), kube.URL, "https://kube.example.com", 1)
	if rec := do("POST", k8sClustersPath, foreign); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "gke_any_server_host") {
		t.Fatalf("foreign host = %d %s", rec.Code, rec.Body.String())
	}
	local := strings.Replace(string(raw), `"auth":"gcp_gke"`, `"auth":"gcp_gke","kind":"local"`, 1)
	if rec := do("POST", k8sClustersPath, local); rec.Code != http.StatusForbidden && rec.Code != http.StatusBadRequest {
		t.Fatalf("local gke = %d %s", rec.Code, rec.Body.String())
	}
	if len(sec.vals) != 0 {
		t.Fatal("a refused connect must store nothing")
	}
}

func TestLoadK8sClientRefusesNonRemoteCloudRows(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(&fakeK8sSecrets{vals: map[string]string{}}))
	for _, mode := range []string{k8sAuthEKS, k8sAuthGKE} {
		_, err := rt.loadK8sClient(context.Background(), store.K8sCluster{Name: "x", Kind: store.K8sClusterKindLocal, AuthMode: mode})
		if err == nil || !strings.Contains(err.Error(), "kind remote") {
			t.Fatalf("%s local row: err = %v", mode, err)
		}
	}
}
