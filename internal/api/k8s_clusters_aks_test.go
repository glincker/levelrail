package api

import (
	"context"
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

func TestAksConnectGateRefusals(t *testing.T) {
	kube := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":{"resourceRules":[{"verbs":["get"],"apiGroups":[""],"resources":["pods"]}]}}`))
	}))
	defer kube.Close()
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kube.Certificate().Raw}))
	db := openTestDB(t)
	sec := &fakeK8sSecrets{vals: map[string]string{}}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(sec))
	aksOn := false
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) {
		switch k {
		case "APP_K8S_CLUSTERS_ENABLED", "APP_K8S_ALLOW_PRIVATE_API":
			return "true", true
		case "APP_K8S_AKS_ENABLED":
			return strconv.FormatBool(aksOn), true
		}
		return "", false
	})
	cookie := loginTestSession(t, rt, db)
	do := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, "POST", k8sClustersPath, body))
		return rec
	}
	mk := func(server, tenant string) string {
		raw, _ := json.Marshal(map[string]any{
			"name": "aks1", "auth": "azure_aks", "server": server, "ca": ca,
			"aks": map[string]string{"tenant_id": tenant, "client_id": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", "client_secret": "topsecretvalue"},
		})
		return string(raw)
	}
	good := "11111111-2222-3333-4444-555555555555"
	if rec := do(mk(kube.URL, good)); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "k8s_aks_disabled") {
		t.Fatalf("aks off = %d %s", rec.Code, rec.Body.String())
	}
	aksOn = true
	if rec := do(mk(kube.URL, "../evil")); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "topsecretvalue") {
		t.Fatalf("bad tenant = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(mk(kube.URL, good)); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "aks_any_server_host") {
		t.Fatalf("foreign host = %d %s", rec.Code, rec.Body.String())
	}
	local := strings.Replace(mk(kube.URL, good), `"auth":"azure_aks"`, `"auth":"azure_aks","kind":"local"`, 1)
	if rec := do(local); rec.Code != http.StatusForbidden && rec.Code != http.StatusBadRequest {
		t.Fatalf("local aks = %d %s", rec.Code, rec.Body.String())
	}
	if len(sec.vals) != 0 {
		t.Fatal("a refused connect must store nothing")
	}
}

func TestLoadK8sClientRefusesNonRemoteAKSRow(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(&fakeK8sSecrets{vals: map[string]string{}}))
	_, err := rt.loadK8sClient(context.Background(), store.K8sCluster{Name: "x", Kind: store.K8sClusterKindLocal, AuthMode: k8sAuthAKS})
	if err == nil || !strings.Contains(err.Error(), "kind remote") {
		t.Fatalf("err = %v", err)
	}
}
