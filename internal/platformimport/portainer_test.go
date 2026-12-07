package platformimport

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport/fakeportainer"
)

func TestPortainerPlan(t *testing.T) {
	fake := fakeportainer.New()
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)
	src, err := NewSource(Portainer, srv.URL, fakeportainer.Key, testOpts)
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v := fake.Violations(); len(v) != 0 {
		t.Fatalf("source was written to: %v", v)
	}
	if len(d.ComposeApps) != 2 || len(d.Unsupported) != 1 {
		t.Fatalf("compose %d unsupported %d", len(d.ComposeApps), len(d.Unsupported))
	}
	site := d.ComposeApps[0]
	if site.Name != "site" || site.Project != "primary" || site.Verdict != ComposeReady || len(site.Volumes) != 1 || site.Volumes[0] != "webdata" {
		t.Errorf("site: %+v", site)
	}
	_, secrets := site.SplitEnv()
	if secrets["DB_PASSWORD"] != fakeportainer.SecretVal {
		t.Errorf("secret env not flagged: %+v", site.Env)
	}
	api := d.ComposeApps[1]
	if len(api.Notes) != 2 || api.Notes[0].Area != "swarm" || api.Notes[1].Area != "git" {
		t.Errorf("api notes: %+v", api.Notes)
	}
	p := BuildPlan(d, PlanOptions{})
	out := ""
	for _, n := range p.Report.Notes {
		out += n + "\n"
	}
	if !strings.Contains(out, "registry credentials") {
		t.Errorf("gap list missing: %s", out)
	}
	if strings.Contains(out+strings.Join(p.Report.Notes, ""), fakeportainer.Key) {
		t.Error("api key leaked into the report")
	}
}

func TestPortainerBadKey(t *testing.T) {
	srv := httptest.NewServer(fakeportainer.New().Handler())
	t.Cleanup(srv.Close)
	src, _ := NewPortainer(srv.URL, "wrong-key-value", testOpts)
	if _, err := src.Discover(context.Background()); err == nil || strings.Contains(err.Error(), "wrong-key-value") {
		t.Fatalf("want a redacted error, got %v", err)
	}
}
