package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/hetznerhub"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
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

func TestHetznerWritesDryRunStepUpConfirmAndAudit(t *testing.T) {
	const token = "hz-write-token" //nolint:gosec // a fake token for httptest
	var writes atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /servers/7":
			_, _ = fmt.Fprint(w, `{"server":{"id":7,"name":"web-1","status":"running","labels":{"env":"dev"}}}`)
		case "GET /firewalls/9":
			_, _ = fmt.Fprint(w, `{"firewall":{"id":9,"name":"fw","rules":[{"direction":"in","protocol":"tcp","port":"22","source_ips":["0.0.0.0/0"],"destination_ips":[]}],"applied_to":[]}}`)
		case "POST /firewalls/9/actions/set_rules", "POST /servers/7/actions/reboot", "POST /servers/7/actions/shutdown", "DELETE /servers/7":
			writes.Add(1)
			_, _ = fmt.Fprint(w, `{"action":{"id":42,"command":"x","status":"running","progress":0,"started":"t","finished":null}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()

	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	mem := hetznerMemSecrets{hetznerhub.SecretService + "/" + hetznerhub.SecretKey: token}
	rt.hetznerHub = hetznerhub.New(mem).WithBase(fake.URL)
	const srvPath = "/api/v1/hetzner/servers/7"

	rec := doPolicy(t, rt, cookie, http.MethodPost, srvPath+"/actions/shutdown", `{"dry_run":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"step_up":{"required":true`) || !strings.Contains(rec.Body.String(), `"name":"web-1"`) || writes.Load() != 0 {
		t.Fatalf("dry run %d writes %d: %s", rec.Code, writes.Load(), rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPost, srvPath+"/actions/shutdown", ""); rec.Code != http.StatusForbidden || writes.Load() != 0 {
		t.Fatalf("shutdown without step-up %d writes %d: %s", rec.Code, writes.Load(), rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodDelete, srvPath, `{"confirm":""}`); rec.Code != http.StatusBadRequest || writes.Load() != 0 {
		t.Fatalf("delete without confirm %d: %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodDelete, srvPath, `{"confirm":"web-1"}`); rec.Code != http.StatusForbidden || writes.Load() != 0 {
		t.Fatalf("delete without step-up %d writes %d: %s", rec.Code, writes.Load(), rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/hetzner/firewalls/9/rules", `{"rules":[]}`); rec.Code != http.StatusForbidden || writes.Load() != 0 {
		t.Fatalf("rules removal without step-up %d writes %d: %s", rec.Code, writes.Load(), rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPost, srvPath+"/actions/reboot", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"42"`) || strings.Contains(rec.Body.String(), token) || writes.Load() != 1 {
		t.Fatalf("reboot %d writes %d: %s", rec.Code, writes.Load(), rec.Body)
	}
	entries, err := rt.auditLog.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, e := range entries {
		if e.Action == "hetzner.server.reboot" {
			rows++
			if strings.Contains(e.Detail, token) {
				t.Fatalf("token in audit detail")
			}
		}
	}
	if rows != 1 {
		t.Fatalf("reboot audit rows %d", rows)
	}

	agent := mintAgent(t, rt, "reader", []string{AbilityRead}, agentIdentity{})
	req := httptest.NewRequest(http.MethodPost, srvPath+"/actions/reboot", nil)
	req.Header.Set("Authorization", "Bearer "+agent)
	rr := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden || writes.Load() != 1 {
		t.Fatalf("non-root %d", rr.Code)
	}
}

func TestHetznerHubNarrowerRotationAnswers409AndKeepsToken(t *testing.T) {
	const wide, narrow = "hz-wide-token", "hz-narrow-token" //nolint:gosec // fake tokens for httptest
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		key := strings.TrimPrefix(r.URL.Path, "/")
		if auth != "Bearer "+wide && auth != "Bearer "+narrow {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if auth == "Bearer "+narrow && key == "volumes" {
			w.WriteHeader(http.StatusForbidden)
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
	slot := hetznerhub.SecretService + "/" + hetznerhub.SecretKey

	if rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/hetzner", `{"token":"`+wide+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("connect %d: %s", rec.Code, rec.Body)
	}
	rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/hetzner", `{"token":"`+narrow+`"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "volumes") || strings.Contains(rec.Body.String(), narrow) || mem[slot] != wide {
		t.Fatalf("narrower %d: %s stored %q", rec.Code, rec.Body, mem[slot])
	}
	if rec = doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/hetzner", `{"token":"`+narrow+`","allow_narrower":true}`); rec.Code != http.StatusOK || mem[slot] != narrow {
		t.Fatalf("allowed %d: %s", rec.Code, rec.Body)
	}
}

func TestHubErrorRestoreFailedTellsOperatorToRecheck(t *testing.T) {
	rt, _ := newTestRouter(t)
	err := errors.Join(errors.New("save check"), hubs.ErrRestoreFailed)
	for name, mapErr := range map[string]func(http.ResponseWriter, string, error){
		"hetzner": rt.hetznerHubError, "digitalocean": rt.digitalOceanHubError, "cloudflare": rt.cloudflareHubError,
	} {
		rec := httptest.NewRecorder()
		mapErr(rec, "api: connect hub", err)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "recheck") {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}
