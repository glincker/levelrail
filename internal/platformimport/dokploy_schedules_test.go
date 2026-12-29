package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func dokployScheduleServer(t *testing.T, scheduleStatus int) *httptest.Server {
	t.Helper()
	routes := map[string]string{
		"/api/project.all":                      `[{"projectId":"p1","name":"shop","applications":[{"applicationId":"a1","name":"web"}],"compose":[{"composeId":"c1","name":"stack"}]}]`,
		"/api/application.one?applicationId=a1": `{"applicationId":"a1","name":"web","sourceType":"docker","dockerImage":"nginx:1"}`,
		"/api/compose.one?composeId=c1":         `{"composeId":"c1","name":"stack","composeFile":"services:\n  api:\n    image: nginx:1\n"}`,
		"/api/server.all":                       `[{"serverId":"s1","name":"edge"}]`,
		"/api/schedule.list?id=a1&scheduleType=application": `[
			{"name":"Nightly report","cronExpression":"0 2 * * *","command":"php report.php","enabled":true},
			{"name":"nightly report","cronExpression":"0 3 * * *","command":"php other.php","enabled":true,"timezone":"Europe/Paris"},
			{"name":"paused","cronExpression":"@daily","command":"php paused.php","enabled":false}]`,
		"/api/schedule.list?id=c1&scheduleType=compose":             `[{"name":"prune","cronExpression":"0 4 * * *","command":"prune","enabled":true}]`,
		"/api/schedule.list?id=dokploy&scheduleType=dokploy-server": `[]`,
		"/api/schedule.list?id=s1&scheduleType=server":              `[{"name":"cleanup","cronExpression":"0 5 * * *","command":"host-only-cmd","enabled":true}]`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scheduleStatus != http.StatusOK && r.URL.Path == "/api/schedule.list" {
			http.Error(w, "nope", scheduleStatus)
			return
		}
		key := r.URL.Path
		if q := r.URL.RawQuery; q != "" {
			key += "?" + q
		}
		body, ok := routes[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func discoverSchedules(t *testing.T, status int) *Discovery {
	t.Helper()
	src, err := NewDokploy(dokployScheduleServer(t, status).URL, "key-fixture", testOpts)
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 1 || len(d.ComposeApps) != 1 {
		t.Fatalf("apps=%d compose=%d", len(d.Apps), len(d.ComposeApps))
	}
	return d
}

func noteText(notes []Note) string {
	var b strings.Builder
	for _, n := range notes {
		b.WriteString(n.Reason + " | " + n.Manual + "\n")
	}
	return b.String()
}

func TestDokploySchedules(t *testing.T) {
	d := discoverSchedules(t, http.StatusOK)
	crons := d.Apps[0].Crons
	if len(crons) != 2 || crons[0] != (Cron{Name: "nightly-report", Schedule: "0 2 * * *", Command: "php report.php"}) || crons[1].Name != "nightly-report-2" {
		t.Fatalf("crons: %+v", crons)
	}
	app := noteText(d.Apps[0].Notes)
	for _, want := range []string{"paused is disabled", "jobs create", "Europe/Paris"} {
		if !strings.Contains(app, want) {
			t.Errorf("app notes miss %q: %s", want, app)
		}
	}
	if c := noteText(d.ComposeApps[0].Notes); !strings.Contains(c, "scheduled job prune") {
		t.Errorf("compose notes: %s", c)
	}
	if len(d.Unsupported) != 1 || d.Unsupported[0].Name != "cleanup" || strings.Contains(d.Unsupported[0].Reason+d.Unsupported[0].Manual, "host-only-cmd") {
		t.Errorf("unsupported: %+v", d.Unsupported)
	}
}

func TestDokploySchedulesReadFailureWarns(t *testing.T) {
	d := discoverSchedules(t, http.StatusInternalServerError)
	if len(d.Apps[0].Crons) != 0 {
		t.Errorf("crons: %+v", d.Apps[0].Crons)
	}
	if w := strings.Join(d.Warnings, "\n"); strings.Count(w, "could not read scheduled jobs") != 1 {
		t.Errorf("warnings: %v", d.Warnings)
	}
}
