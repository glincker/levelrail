package api

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestCloudflareActivityArea(t *testing.T) {
	for _, c := range []struct{ action, path, want string }{
		{"cloudflare.dns.create", "/api/v1/cloudflare/zones/z/dns", "dns"},
		{"cloudflare.tunnel.delete", "", "tunnels"},
		{"", "/api/v1/cloudflare/protect/apply", "protect"},
		{"cloudflare.sync.dns", "", "sync"},
		{"cloudflare.connect", "/api/v1/cloudflare", "other"},
	} {
		if got := activityArea(c.action, c.path); got != c.want {
			t.Errorf("area(%q,%q)=%q want %q", c.action, c.path, got, c.want)
		}
	}
	if got := csvSafeCell("=1+1"); got != "'=1+1" {
		t.Errorf("formula cell %q", got)
	}
}

func TestCloudflareActivityFeed(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"message":"boom"}]}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"success":true,"result":[{"id":"cf1","when":%q,"action":{"type":"update","result":true},"actor":{"email":"carol@example.com","type":"user"},"resource":{"id":"r1","type":"zone"},"zone":{"name":"example.com"},"metadata":{"note":"x"}}],"result_info":{"page":1,"total_pages":1}}`, now.Add(-30*time.Second).Format(time.RFC3339))
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	add := func(id, actor, action, method, path, detail string, ago time.Duration) {
		e := store.AuditEntry{ID: id, ActorType: "session", ActorName: actor, Ability: AbilityRoot, Method: method, Path: path, StatusCode: 200,
			CreatedAt: store.FormatAuditTime(now.Add(-ago)), ClientKind: "api", Action: action, Detail: detail}
		if err := db.SaveAuditEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	add("aud_1", "alice@example.com", "cloudflare.dns.create", "POST", "/api/v1/cloudflare/zones/z1/dns", `{"name":"a.example.com"}`, 3*time.Minute)
	add("aud_2", "bob@example.com", "cloudflare.tunnel.delete", "DELETE", "/api/v1/cloudflare/tunnels/t1", `{"name":"edge","result":"failed"}`, time.Minute)
	add("aud_3", "alice@example.com", "", "POST", "/api/v1/cloudflare/protect/apply", "", 5*time.Minute)
	add("aud_4", "alice@example.com", "", "GET", "/api/v1/cloudflare/tunnels", "", 6*time.Minute)
	add("aud_5", "bob@example.com", "cloudflare.dns.update", "PUT", "/api/v1/cloudflare/zones/z1/dns/r", `{"name":"=cmd|calc"}`, 2*time.Minute)
	sc := store.HubScope{Org: store.DefaultTeamID, Provider: "cloudflare"}
	runID, err := db.StartHubSyncRun(ctx, sc, "b1", "dns", now.Add(-4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishHubSyncRun(ctx, runID, "success", map[string]int{"seen": 3}, "", now.Add(-4*time.Minute)); err != nil {
		t.Fatal(err)
	}

	get := func(q string) cloudflareActivityList {
		t.Helper()
		rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/activity"+q, "")
		var l cloudflareActivityList
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &l) != nil {
			t.Fatalf("GET %s: %d %s", q, rec.Code, rec.Body)
		}
		return l
	}
	ids := func(l cloudflareActivityList) string {
		var s []string
		for _, it := range l.Items {
			s = append(s, strings.TrimPrefix(it.ID, "a_"))
		}
		return strings.Join(s, ",")
	}

	all := get("")
	if got, want := ids(all), "c_cf1,aud_2,aud_5,aud_1,s_"+runID+",aud_3"; got != want || all.Sources["cloudflare"] != "ok" {
		t.Fatalf("merge order %q want %q (%v)", got, want, all.Sources)
	}
	if all.Items[1].Area != "tunnels" || all.Items[1].Status != "failed" || all.Items[2].Area != "dns" || all.Items[5].Area != "protect" || all.Items[4].Area != "sync" || all.Items[0].Area != "cloudflare" {
		t.Fatalf("areas wrong: %+v", all.Items)
	}
	if got := ids(get("?actor=ALICE&source=local")); got != "aud_1,aud_3" {
		t.Fatalf("actor filter %q", got)
	}
	if got := ids(get("?area=dns,sync&source=local")); got != "aud_5,aud_1,s_"+runID {
		t.Fatalf("area filter %q", got)
	}
	p1 := get("?limit=2")
	if len(p1.Items) != 2 || p1.NextCursor == "" {
		t.Fatalf("page 1: %+v", p1)
	}
	if got := ids(get("?limit=2&cursor=" + p1.NextCursor)); got != "aud_5,aud_1" {
		t.Fatalf("page 2 %q", got)
	}

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/activity?format=csv&source=local", "")
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("csv %d %v: %s", rec.Code, err, rec.Body)
	}
	if strings.Join(rows[0], ",") != "at,area,action,actor,target,status,source,summary" || len(rows) != 6 || rows[2][4] != "'=cmd|calc" {
		t.Fatalf("csv rows: %v", rows)
	}

	d := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/activity/a_aud_2", "")
	if d.Code != http.StatusOK || !strings.Contains(d.Body.String(), `"method":"DELETE"`) || !strings.Contains(d.Body.String(), `"status_code":200`) {
		t.Fatalf("audit detail %d: %s", d.Code, d.Body)
	}
	d = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/activity/s_"+runID, "")
	if d.Code != http.StatusOK || !strings.Contains(d.Body.String(), `"seen":3`) {
		t.Fatalf("sync detail %d: %s", d.Code, d.Body)
	}
	for _, id := range []string{"a_aud_4", "a_nope", "s_nope", "x_1", "c_cf1"} {
		d = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/activity/"+id, "")
		if id == "c_cf1" {
			if d.Code != http.StatusOK {
				t.Fatalf("cloudflare detail %d: %s", d.Code, d.Body)
			}
			continue
		}
		if d.Code != http.StatusNotFound || !strings.Contains(d.Body.String(), `"error":"not_found"`) {
			t.Fatalf("%s: %d %s", id, d.Code, d.Body)
		}
	}

	fail.Store(true)
	down := get("")
	if down.Sources["cloudflare"] != "unavailable" || down.Sources["levelrail"] != "ok" || strings.HasPrefix(ids(down), "c_") || len(down.Items) != 5 {
		t.Fatalf("cloudflare down: %v %q", down.Sources, ids(down))
	}
}
