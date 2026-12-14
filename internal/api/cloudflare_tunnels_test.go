package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

// fakeCFTunnels is a Cloudflare account with tunnels plus one zone of DNS records.
type fakeCFTunnels struct {
	mu      sync.Mutex
	tunnels map[string]map[string]any
	conns   map[string]int
	ingress map[string][]map[string]any
	recs    []map[string]any
	deleted []string
	nextRec int
}

func (f *fakeCFTunnels) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := func(result any) {
		b, _ := json.Marshal(result)
		_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, b)
	}
	const tun = "/accounts/acc1/cfd_tunnel"
	const dns = "/zones/z1/dns_records"
	p := r.URL.Path
	switch {
	case p == "/zones":
		ok([]map[string]any{{"id": "z1", "name": "example.com"}})
	case p == tun && r.Method == http.MethodGet:
		list := []map[string]any{}
		for _, t := range f.tunnels {
			list = append(list, t)
		}
		ok(list)
	case p == tun && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		t := map[string]any{"id": "t-new", "name": body["name"], "status": "inactive", "created_at": "2026-12-14T00:00:00Z"}
		f.tunnels["t-new"] = t
		ok(t)
	case strings.HasPrefix(p, tun+"/"):
		parts := strings.Split(strings.TrimPrefix(p, tun+"/"), "/")
		id, tail := parts[0], ""
		if len(parts) > 1 {
			tail = parts[1]
		}
		if _, exists := f.tunnels[id]; !exists {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"message":"not found"}]}`)
			return
		}
		switch {
		case tail == "" && r.Method == http.MethodGet:
			ok(f.tunnels[id])
		case tail == "" && r.Method == http.MethodDelete:
			f.deleted = append(f.deleted, id)
			delete(f.tunnels, id)
			ok(map[string]any{"id": id})
		case tail == "connections" && r.Method == http.MethodGet:
			cs := []map[string]any{}
			for i := 0; i < f.conns[id]; i++ {
				cs = append(cs, map[string]any{"id": fmt.Sprintf("c%d", i), "arch": "linux_amd64", "version": "2026.1.0",
					"conns": []map[string]any{{"colo_name": "AMS", "origin_ip": "1.2.3.4", "opened_at": "2026-12-14T00:00:00Z"}}})
			}
			ok(cs)
		case tail == "connections" && r.Method == http.MethodDelete:
			f.conns[id] = 0
			ok(map[string]any{})
		case tail == "configurations" && r.Method == http.MethodGet:
			ok(map[string]any{"config": map[string]any{"ingress": append(append([]map[string]any{}, f.ingress[id]...), map[string]any{"service": "http_status:404"})}})
		case tail == "configurations" && r.Method == http.MethodPut:
			var body struct {
				Config struct {
					Ingress []map[string]any `json:"ingress"`
				} `json:"config"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.ingress[id] = nil
			for _, in := range body.Config.Ingress {
				if in["hostname"] != nil {
					f.ingress[id] = append(f.ingress[id], in)
				}
			}
			ok(map[string]any{})
		case tail == "token":
			ok("tok-secret")
		}
	case p == dns && r.Method == http.MethodGet:
		out := []map[string]any{}
		for _, rec := range f.recs {
			if n := r.URL.Query().Get("name"); n == "" || n == rec["name"] {
				out = append(out, rec)
			}
		}
		ok(out)
	case p == dns && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.nextRec++
		body["id"] = fmt.Sprintf("new%d", f.nextRec)
		f.recs = append(f.recs, body)
		ok(body)
	case strings.HasPrefix(p, dns+"/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(p, dns+"/")
		for i, rec := range f.recs {
			if rec["id"] == id {
				f.recs = append(f.recs[:i], f.recs[i+1:]...)
			}
		}
		ok(map[string]any{"id": id})
	default:
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func TestCloudflareTunnelsAPI(t *testing.T) {
	fake := &fakeCFTunnels{
		tunnels: map[string]map[string]any{"t-ext": {"id": "t-ext", "name": "edge", "status": "healthy", "created_at": "2026-01-01T00:00:00Z"}},
		conns:   map[string]int{"t-ext": 1},
		ingress: map[string][]map[string]any{"t-ext": {{"hostname": "old.example.com", "service": "http://localhost:80"}}},
		recs:    []map[string]any{cfRec("r-taken", "A", "taken.example.com", "9.9.9.9", 1, "")},
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	const base = "/api/v1/cloudflare/tunnels"

	rec := doPolicy(t, rt, cookie, http.MethodGet, base, "")
	var list cloudflareTunnelList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list.Tunnels) != 1 {
		t.Fatalf("list %d: %s", rec.Code, rec.Body)
	}
	ext := list.Tunnels[0]
	if ext.Managed || len(ext.Connectors) != 1 || ext.Connectors[0].Colo != "AMS" || ext.Connectors[0].Arch != "linux_amd64" || len(ext.Hostnames) != 1 || ext.Hostnames[0].ZoneID != "z1" || ext.Hostnames[0].CNAMEOK {
		t.Fatalf("external tunnel wrong: %+v", ext)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPost, base, `{"name":"edge2","dry_run":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"plan"`) || len(fake.tunnels) != 1 {
		t.Fatalf("create dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, base, `{"name":"edge2"}`)
	var created cloudflareTunnelCreated
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusCreated || !created.Run.ShownOnce || !created.Tunnel.Managed ||
		!strings.Contains(created.Run.Docker, "tok-secret") || !strings.Contains(created.Run.Systemd, "tok-secret") {
		t.Fatalf("create %d: %s", rec.Code, rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodGet, base+"/t-new/run", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up_required") || strings.Contains(rec.Body.String(), "tok-secret") {
		t.Fatalf("run without grant %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, base+"/t-new/status", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"inactive"`) || !strings.Contains(rec.Body.String(), `"checked_at"`) {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPut, base+"/t-ext/hostnames", `{"hostnames":[{"hostname":"a.example.com","service":"http://localhost:1"}]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"not_managed"`) {
		t.Fatalf("unmanaged hostnames %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPut, base+"/t-new/hostnames", `{"hostnames":[{"hostname":"taken.example.com","service":"http://localhost:1"}],"dry_run":true}`)
	var conflict map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil || rec.Code != http.StatusConflict || conflict["error"] != "dns_conflict" || conflict["hostname"] != "taken.example.com" || conflict["record_id"] != "r-taken" {
		t.Fatalf("dns conflict %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPut, base+"/t-new/hostnames", `{"hostnames":[{"hostname":"app.example.com","service":"http://localhost:8080"}],"dry_run":true}`)
	var dry cloudflareTunnelHostnamesDryRun
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || rec.Code != http.StatusOK || len(dry.Diff) != 1 || dry.Diff[0].Op != "add" || dry.Critical || len(fake.recs) != 1 {
		t.Fatalf("hostnames dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPut, base+"/t-new/hostnames", `{"hostnames":[{"hostname":"app.example.com","service":"http://localhost:8080"}]}`)
	var applied struct {
		Tunnel cloudflarehub.Tunnel `json:"tunnel"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil || rec.Code != http.StatusOK || len(applied.Tunnel.Hostnames) != 1 || !applied.Tunnel.Hostnames[0].CNAMEOK {
		t.Fatalf("hostnames apply %d: %s", rec.Code, rec.Body)
	}
	if got := fake.recs[len(fake.recs)-1]; got["content"] != "t-new.cfargotunnel.com" || got["proxied"] != true || !strings.Contains(fmt.Sprint(got["comment"]), cloudflarehub.ManagedMarker) {
		t.Fatalf("cname wrong: %v", got)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPut, base+"/t-new/hostnames", `{"hostnames":[{"hostname":"web.example.com","service":"http://localhost:8080"}],"dry_run":true}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || len(dry.Diff) != 2 || !dry.Critical || dry.StepUp == nil {
		t.Fatalf("removal dry run %d: %s", rec.Code, rec.Body)
	}

	fake.conns["t-new"] = 1
	rec = doPolicy(t, rt, cookie, http.MethodDelete, base+"/t-new?dry_run=true", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"tunnel_has_connectors"`) {
		t.Fatalf("delete with connectors %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodDelete, base+"/t-new?dry_run=true&force=true", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "app.example.com") || len(fake.deleted) != 0 {
		t.Fatalf("delete dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodDelete, base+"/t-new?force=true", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up_required") || len(fake.deleted) != 0 {
		t.Fatalf("delete without grant %d: %s", rec.Code, rec.Body)
	}
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())
	rec = doPolicy(t, rt, cookie, http.MethodDelete, base+"/t-new?force=true", "")
	if rec.Code != http.StatusOK || len(fake.deleted) != 1 || len(fake.recs) != 1 {
		t.Fatalf("forced delete %d: %s deleted=%v recs=%d", rec.Code, rec.Body, fake.deleted, len(fake.recs))
	}
	rec = doPolicy(t, rt, cookie, http.MethodDelete, base+"/t-ext?force=true", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"not_managed"`) {
		t.Fatalf("unmanaged delete %d: %s", rec.Code, rec.Body)
	}
}
