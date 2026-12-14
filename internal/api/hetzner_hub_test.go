package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/hetznerhub"
	"github.com/glincker/levelrail/internal/secrets"
)

type hetznerMemSecrets map[string]string

func (m hetznerMemSecrets) SetValue(_ context.Context, s, k, v string) error {
	m[s+"/"+k] = v
	return nil
}
func (m hetznerMemSecrets) Resolve(_ context.Context, s, k string) (string, error) {
	if v, ok := m[s+"/"+k]; ok {
		return v, nil
	}
	return "", secrets.ErrValueNotFound
}
func (m hetznerMemSecrets) DeleteAll(_ context.Context, s string) error {
	for k := range m {
		if strings.HasPrefix(k, s+"/") {
			delete(m, k)
		}
	}
	return nil
}

func TestHetznerHubConnectAndInventory(t *testing.T) {
	const token = "hz-token-abcdef"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/")
		if key == "servers" {
			_, _ = fmt.Fprint(w, `{"servers":[{"id":7,"name":"web-1","status":"running"}],"meta":{"pagination":{"page":1,"next_page":null}}}`)
			return
		}
		body, _ := json.Marshal(map[string]any{key: []any{}, "meta": map[string]any{"pagination": map[string]any{"page": 1, "next_page": nil}}})
		_, _ = w.Write(body)
	}))
	defer fake.Close()

	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	mem := hetznerMemSecrets{}
	rt.hetznerHub = hetznerhub.New(mem).WithBase(fake.URL)

	rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/hetzner", `{"token":"`+token+`"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), token) || !strings.Contains(rec.Body.String(), `"connected":true`) {
		t.Fatalf("connect %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hetzner/inventory?kind=servers", "")
	var page struct {
		Items []struct{ Name string } `json:"items"`
		Total int                     `json:"total"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil || page.Total != 1 || page.Items[0].Name != "web-1" {
		t.Fatalf("inventory %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hetzner/inventory?kind=volumes", "")
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty list must be []: %s", rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/hetzner/inventory?kind=nope", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad kind %d", rec.Code)
	}

	tok := mintAgent(t, rt, "reader", []string{AbilityRead}, agentIdentity{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/hetzner", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-root %d", rr.Code)
	}

	if rec = doPolicy(t, rt, cookie, http.MethodDelete, "/api/v1/hetzner", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"connected":false`) {
		t.Fatalf("disconnect %d: %s", rec.Code, rec.Body)
	}
}
