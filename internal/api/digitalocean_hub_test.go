package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/secrets"
)

func TestDigitalOceanHubConnectInventoryAndSummary(t *testing.T) {
	const token = "dop_v1_abcdef"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v2/account":
			_, _ = fmt.Fprint(w, `{"account":{"status":"active","email":"x@example.test"}}`)
		case "/v2/droplets":
			_, _ = fmt.Fprint(w, `{"droplets":[{"id":7,"name":"web-1","status":"active","size_slug":"s-1vcpu-1gb","region":{"slug":"nyc3"},"networks":{"v4":[{"ip_address":"203.0.113.9","type":"public"}]},"tags":["prod"]}],"meta":{"total":1}}`)
		case "/v2/domains/example.test/records":
			_, _ = fmt.Fprint(w, `{"domain_records":[{"id":3,"type":"A","name":"@","data":"203.0.113.9","ttl":300}],"meta":{"total":1}}`)
		default:
			key := strings.TrimPrefix(strings.ReplaceAll(r.URL.Path, "/v2/kubernetes/clusters", "/v2/kubernetes_clusters"), "/v2/")
			body, _ := json.Marshal(map[string]any{key: []any{}, "meta": map[string]int{"total": 0}})
			_, _ = w.Write(body)
		}
	}))
	defer fake.Close()

	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	mem := hetznerMemSecrets{}
	rt.digitalOceanHub = dohub.New(mem, secrets.ErrValueNotFound).WithBase(fake.URL)

	rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/digitalocean", `{"token":"`+token+`"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), token) || !strings.Contains(rec.Body.String(), `"connected":true`) || !strings.Contains(rec.Body.String(), `"not_readable_kinds":["spaces"]`) {
		t.Fatalf("connect %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/digitalocean/inventory?kind=droplets", "")
	var page struct {
		Items []struct {
			Name string
			IPs  []string
			Tags []string
		} `json:"items"`
		Total int `json:"total"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil || page.Total != 1 || page.Items[0].Name != "web-1" || page.Items[0].IPs[0] != "203.0.113.9" || page.Items[0].Tags[0] != "prod" {
		t.Fatalf("inventory %d: %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/digitalocean/inventory?kind=volumes", ""); !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty list must be []: %s", rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/digitalocean/inventory?kind=domain_records", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("records without domain %d", rec.Code)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/digitalocean/inventory?kind=domain_records&domain=example.test", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"data":"203.0.113.9"`) {
		t.Fatalf("records %d: %s", rec.Code, rec.Body)
	}
	for _, kind := range []string{"nope", "spaces"} {
		if rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/digitalocean/inventory?kind="+kind, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("kind %s %d", kind, rec.Code)
		}
	}

	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hubs/digitalocean", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"droplets":1`) || !strings.Contains(rec.Body.String(), `"kubernetes_clusters":0`) {
		t.Fatalf("hub summary %d: %s", rec.Code, rec.Body)
	}

	tok := mintAgent(t, rt, "reader", []string{AbilityRead}, agentIdentity{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/digitalocean", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-root %d", rr.Code)
	}

	if rec = doPolicy(t, rt, cookie, http.MethodDelete, "/api/v1/digitalocean", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"connected":false`) {
		t.Fatalf("disconnect %d: %s", rec.Code, rec.Body)
	}
}

func TestDigitalOceanHubRejectsBadTokenAndIsUnconfigured501(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer fake.Close()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/digitalocean", ""); rec.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured %d", rec.Code)
	}
	mem := hetznerMemSecrets{}
	rt.digitalOceanHub = dohub.New(mem, secrets.ErrValueNotFound).WithBase(fake.URL)
	if rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/digitalocean", `{"token":"dop_v1_bad"}`); rec.Code != http.StatusBadRequest || len(mem) != 0 {
		t.Fatalf("bad token %d stored %v", rec.Code, mem)
	}
}
