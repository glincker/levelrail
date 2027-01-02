package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/datamigrate"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type mapResolver map[string]datamigrate.DomainState

func (m mapResolver) Lookup(_ context.Context, d string) datamigrate.DomainState { return m[d] }

func seedImportedApp(t *testing.T, db *store.DB, name string, domains []string, ready bool) {
	t.Helper()
	ctx := context.Background()
	err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", Port: 80, Domains: domains,
		Labels:  map[string]string{platformimport.LabelSourceID: "coolify:" + name},
		Volumes: []store.ServiceVolume{{Name: "app-" + name + "-data", ContainerPath: "/data"}}})
	if err != nil {
		t.Fatal(err)
	}
	status := reconcile.ConditionFalse
	if ready {
		status = reconcile.ConditionTrue
	}
	if err := db.UpsertConditions(ctx, "application/"+name, []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: status, Reason: "Probe"}}); err != nil {
		t.Fatal(err)
	}
}

func TestCutoverReport(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedImportedApp(t, db, "shop", []string{"shop.example.com"}, true)
	seedImportedApp(t, db, "blog", []string{"blog.example.com"}, true)
	seedImportedApp(t, db, "broken", []string{"broken.example.com"}, false)
	rt.dnsResolver = mapResolver{
		"shop.example.com":   {Addrs: []string{"198.51.100.7"}, TTL: 60, Authoritative: true},
		"blog.example.com":   {Addrs: []string{"198.51.100.7"}, TTL: 3600, Authoritative: true},
		"broken.example.com": {Addrs: []string{"198.51.100.7"}, TTL: 60, Authoritative: true},
	}

	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/migration/cutover?target_ip=203.0.113.10", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	var rep cutoverReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range rep.Domains {
		got[d.Domain] = d.Verdict
	}
	want := map[string]string{"shop.example.com": "go", "blog.example.com": "wait", "broken.example.com": "no-go"}
	for d, v := range want {
		if got[d] != v {
			t.Errorf("%s verdict = %q, want %q", d, got[d], v)
		}
	}
	if rep.Verdict != "no-go" {
		t.Errorf("overall = %q, want the worst verdict", rep.Verdict)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/migration/cutover?target_ip=nope", "")); rec.Code != http.StatusBadRequest {
		t.Errorf("bad target_ip = %d, want 400", rec.Code)
	}
}

func TestVolumeGuideRoute(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedImportedApp(t, db, "shop", nil, true)
	if rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/migration/volumes?source="+url.QueryEscape("x;y"), "")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad source = %d, want 400", rec.Code)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/migration/volumes?source="+url.QueryEscape("root@old.example.com"), ""))
	var out volumeGuideResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Guides) != 1 {
		t.Fatalf("response = %s, %v", rec.Body, err)
	}
	if !strings.Contains(out.Guides[0].Command, "/var/lib/docker/volumes/data/_data/") {
		t.Errorf("command = %s", out.Guides[0].Command)
	}
}

type copyRuntime struct {
	docker.Runtime
	mu      sync.Mutex
	removed int
}

func (c *copyRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: name, Name: name, Running: true}, nil
}
func (c *copyRuntime) Create(context.Context, docker.ContainerSpec) (string, error) { return "h1", nil }
func (c *copyRuntime) Start(context.Context, string) error                          { return nil }
func (c *copyRuntime) Remove(context.Context, string, bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removed++
	return nil
}
func (c *copyRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	script := cmd[len(cmd)-1]
	switch {
	case strings.Contains(script, "pg_dump"):
		return io.NopCloser(strings.NewReader("CREATE TABLE t();")), nil
	case strings.Contains(script, "xpath"):
		return io.NopCloser(strings.NewReader("public.t|3\n")), nil
	}
	return io.NopCloser(strings.NewReader("")), nil
}
func (c *copyRuntime) ExecWithInput(_ context.Context, _ string, _ []string, in io.Reader) (io.ReadCloser, error) {
	_, _ = io.Copy(io.Discard, in)
	return io.NopCloser(strings.NewReader("")), nil
}

func TestCopyDatabaseDataRoute(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	ctx := context.Background()
	for _, d := range []store.DesiredDatabase{{Name: "main", Engine: "postgres", Version: "16"}, {Name: "olap", Engine: "clickhouse", Version: "24"}} {
		if err := db.SaveDesiredDatabase(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	runtime := &copyRuntime{}
	rt.execRuntime = func(string) (docker.Runtime, error) { return runtime, nil }
	body := `{"host":"old.example.com","user":"u","password":"hunter2","database":"app"}`

	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/imports/platform/databases/olap/copy", body)); rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported engine = %d, want 400: %s", rec.Code, rec.Body)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/imports/platform/databases/main/copy", `{"host":"","database":"app"}`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty host = %d, want 400", rec.Code)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/imports/platform/databases/main/copy", body))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("copy = %d: %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatal("response echoes the source password")
	}

	deadline := time.Now().Add(5 * time.Second)
	var res dataImportResource
	for time.Now().Before(deadline) {
		get := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/imports/platform/databases/main", ""))
		_ = json.Unmarshal(get.Body.Bytes(), &res)
		if res.Status != datamigrate.StatusCopying {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if res.Status != datamigrate.StatusVerified || res.Checked != 1 || res.Mismatched != 0 {
		t.Fatalf("final status = %+v", res)
	}
	if strings.Contains(res.Reason, "hunter2") {
		t.Fatal("status leaks the password")
	}

	list := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/imports/platform/databases", ""))
	var all []dataImportResource
	_ = json.Unmarshal(list.Body.Bytes(), &all)
	states := map[string]string{}
	for _, r := range all {
		states[r.Database] = r.Status
	}
	if states["main"] != "verified" || states["olap"] != "unsupported" {
		t.Errorf("list states = %v", states)
	}
}

func TestCutoverTargetIPIsOwnOrPublic(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	rt.dnsAuthority.localIPs = func(context.Context) []netip.Addr {
		return []netip.Addr{netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("169.254.10.1")}
	}
	for ip, want := range map[string]int{
		"203.0.113.10":           http.StatusOK,
		"2001:db8::10":           http.StatusOK,
		"192.168.1.20":           http.StatusOK,
		"::ffff:192.168.1.20":    http.StatusOK,
		"192.168.1.21":           http.StatusBadRequest,
		"10.0.0.5":               http.StatusBadRequest,
		"127.0.0.1":              http.StatusBadRequest,
		"169.254.10.1":           http.StatusBadRequest,
		"169.254.169.254":        http.StatusBadRequest,
		"::ffff:169.254.169.254": http.StatusBadRequest,
		"64:ff9b::a00:5":         http.StatusBadRequest,
		"2002:a00:5::1":          http.StatusBadRequest,
		"fe80::1%25eth0":         http.StatusBadRequest,
	} {
		for _, path := range []string{"cutover", "cutover/verify"} {
			rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/migration/"+path+"?target_ip="+ip, ""))
			if rec.Code != want {
				t.Errorf("%s target_ip=%s: status %d, want %d (%s)", path, ip, rec.Code, want, rec.Body)
			}
		}
	}
}

func TestDataCopyPanicReleasesClaim(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.ClaimDatabaseDataImport(ctx, "main", "db.example.com", 5432, "shop", time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	// The nil embedded runtime panics on first use.
	rt.runDataCopy(&datamigrate.Copier{Runtime: struct{ docker.Runtime }{}},
		datamigrate.Target{Name: "main", Engine: "postgres"}, datamigrate.Source{Host: "db.example.com", Port: 5432}, time.Minute)
	row, ok, err := db.GetDatabaseDataImport(ctx, "main")
	if err != nil || !ok || row.Status != store.DataImportFailed {
		t.Fatalf("import after panic = %+v (found %v, err %v), want failed", row, ok, err)
	}
}
