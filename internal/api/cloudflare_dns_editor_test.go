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

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

// fakeCFDNS is a tiny Cloudflare DNS API over one zone.
type fakeCFDNS struct {
	mu      sync.Mutex
	recs    []map[string]any
	next    int
	writes  int
	lastNew map[string]any
}

func (f *fakeCFDNS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := func(result any) {
		b, _ := json.Marshal(result)
		_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, b)
	}
	const base = "/zones/z1/dns_records"
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/zones":
		ok([]map[string]any{{"id": "z1", "name": "example.com"}})
	case r.Method == http.MethodGet && r.URL.Path == base:
		ok(f.recs)
	case strings.HasPrefix(r.URL.Path, base+"/"):
		id := strings.TrimPrefix(r.URL.Path, base+"/")
		for i, rec := range f.recs {
			if rec["id"] != id {
				continue
			}
			switch r.Method {
			case http.MethodGet:
				ok(rec)
			case http.MethodPatch:
				f.writes++
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				for k, v := range body {
					rec[k] = v
				}
				ok(rec)
			case http.MethodDelete:
				f.writes++
				f.recs = append(f.recs[:i], f.recs[i+1:]...)
				ok(map[string]any{"id": id})
			}
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"success":false,"errors":[{"message":"not found"}]}`)
	case r.Method == http.MethodPost && r.URL.Path == base:
		f.writes++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.next++
		body["id"] = fmt.Sprintf("new%d", f.next)
		f.recs = append(f.recs, body)
		f.lastNew = body
		ok(body)
	default:
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func cfRec(id, typ, name, content string, ttl int, comment string) map[string]any {
	return map[string]any{"id": id, "type": typ, "name": name, "content": content, "ttl": ttl, "proxied": false, "comment": comment, "modified_on": "2026-12-01T00:00:00Z"}
}

func TestCloudflareDNSEditorImportExport(t *testing.T) {
	prio := 10
	mx := cfRec("r5", "MX", "example.com", "mail.example.com", 1, "")
	mx["priority"] = prio
	fake := &fakeCFDNS{recs: []map[string]any{
		cfRec("r1", "NS", "example.com", "ns1.cf.com", 1, ""),
		cfRec("r2", "A", "www.example.com", "1.1.1.1", 300, ""),
		cfRec("r3", "A", "api.example.com", "2.2.2.2", 1, cloudflarehub.ManagedMarker),
		cfRec("r4", "TXT", "example.com", `"v=spf1 -all"`, 1, ""),
		mx,
		cfRec("r6", "CNAME", "blog.example.com", "target.example.net", 1, ""),
	}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)
	const dns = "/api/v1/cloudflare/zones/example.com/dns"

	rec := doPolicy(t, rt, cookie, http.MethodGet, dns, "")
	var list cloudflareDNSList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list.Items) != 6 {
		t.Fatalf("list %d: %s", rec.Code, rec.Body)
	}
	for _, it := range list.Items {
		if (it.ID == "r3") != (it.ManagedBy != nil) {
			t.Fatalf("managed_by wrong on %s", it.ID)
		}
	}

	rec = doPolicy(t, rt, cookie, http.MethodPost, dns, `{"type":"A","name":"new","content":"3.3.3.3","ttl":120}`)
	if rec.Code != http.StatusCreated || !strings.Contains(fmt.Sprint(fake.lastNew["comment"]), cloudflarehub.ManagedMarker) || fake.lastNew["name"] != "new.example.com" {
		t.Fatalf("create %d: %s sent=%v", rec.Code, rec.Body, fake.lastNew)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPatch, dns+"/r2", `{"content":"9.9.9.9"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"not_managed"`) {
		t.Fatalf("unmanaged patch %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPatch, dns+"/r3", `{"content":"2.2.2.7","modified_at":"2020-01-01T00:00:00Z"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"stale"`) {
		t.Fatalf("stale patch %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPatch, dns+"/r3", `{"content":"2.2.2.9"}`)
	if rec.Code != http.StatusOK || fake.recs[2]["content"] != "2.2.2.9" {
		t.Fatalf("managed patch %d: %s", rec.Code, rec.Body)
	}

	writes := fake.writes
	file := "$ORIGIN example.com.\n$TTL 300\nwww IN A 1.1.1.1\nextra 60 IN A 9.9.9.9\n"
	for _, mode := range []string{"merge", "replace"} {
		body, _ := json.Marshal(map[string]any{"format": "bind", "content": file, "mode": mode, "dry_run": true})
		rec = doPolicy(t, rt, cookie, http.MethodPost, dns+"/import", string(body))
		var out cloudflareDNSImportResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.Applied || len(out.Plan.Create) != 1 {
			t.Fatalf("%s dry run %d: %s", mode, rec.Code, rec.Body)
		}
		if (mode == "merge") != (len(out.Plan.Delete) == 0) {
			t.Fatalf("%s deletes %d", mode, len(out.Plan.Delete))
		}
		for _, d := range out.Plan.Delete {
			if d.Type == "NS" {
				t.Fatalf("replace plans to delete the apex NS")
			}
		}
	}
	body, _ := json.Marshal(map[string]any{"format": "bind", "content": file, "mode": "replace"})
	rec = doPolicy(t, rt, cookie, http.MethodPost, dns+"/import", string(body))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up_required") || fake.writes != writes {
		t.Fatalf("replace without grant %d: %s writes %d->%d", rec.Code, rec.Body, writes, fake.writes)
	}

	rec = doPolicy(t, rt, cookie, http.MethodGet, dns+"/export?format=bind", "")
	exported := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") || !strings.Contains(exported, "$ORIGIN example.com.") {
		t.Fatalf("export %d: %s", rec.Code, exported)
	}
	body, _ = json.Marshal(map[string]any{"format": "bind", "content": exported, "mode": "replace", "dry_run": true})
	rec = doPolicy(t, rt, cookie, http.MethodPost, dns+"/import", string(body))
	var round cloudflareDNSImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &round); err != nil || round.Plan.Count() != 0 || len(round.Errors) != 0 {
		t.Fatalf("round trip drifted %d: %s", rec.Code, rec.Body)
	}

	body, _ = json.Marshal(map[string]any{"format": "bind", "content": "bad 60 IN A not-an-ip\n", "dry_run": true})
	rec = doPolicy(t, rt, cookie, http.MethodPost, dns+"/import", string(body))
	var bad struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Line    int    `json:"line"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bad); err != nil || rec.Code != http.StatusBadRequest || bad.Error != cloudflareDNSInvalidZone || bad.Line != 1 || !strings.HasPrefix(bad.Message, "line 1: ") {
		t.Fatalf("bad bind %d: %s", rec.Code, rec.Body)
	}

	writes = fake.writes
	rec = doPolicy(t, rt, cookie, http.MethodDelete, dns+"/r3?dry_run=true", "")
	var dry cloudflareDNSImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || rec.Code != http.StatusOK || dry.Applied || len(dry.Plan.Delete) != 1 || dry.Plan.Delete[0].ID != "r3" || dry.Critical {
		t.Fatalf("delete dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodDelete, dns+"/r2?dry_run=true&force=true", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || rec.Code != http.StatusOK || !dry.Critical || dry.StepUp == nil || !dry.StepUp.Required {
		t.Fatalf("forced delete dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPatch, dns+"/r3?dry_run=true", `{"content":"2.2.2.8"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || rec.Code != http.StatusOK || len(dry.Plan.Update) != 1 || dry.Plan.Update[0].After.Content != "2.2.2.8" {
		t.Fatalf("patch dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, dns, `{"type":"A","name":"dry","content":"4.4.4.4","ttl":120,"dry_run":true}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || rec.Code != http.StatusOK || len(dry.Plan.Create) != 1 {
		t.Fatalf("create dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodDelete, dns+"/r2?dry_run=true", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"not_managed"`) {
		t.Fatalf("unmanaged delete dry run %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, dns, `{"type":"A","name":"www","content":"1.1.1.1","ttl":300}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"conflict"`) {
		t.Fatalf("duplicate create %d: %s", rec.Code, rec.Body)
	}
	if fake.writes != writes || len(fake.recs) != 7 {
		t.Fatalf("dry runs wrote: writes %d->%d records %d", writes, fake.writes, len(fake.recs))
	}
}
