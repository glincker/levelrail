package platformimport

import (
	"context"
	"strings"
	"testing"
)

const composeImportFixture = `services:
  web:
    image: nginx:1.27
    ports: ["8080:80"]
    depends_on: [db]
    command: ["nginx", "-g", "daemon off;"]
    privileged: true
    environment:
      DATABASE_URL: DB_URL
      API_TOKEN: ${API_TOKEN}
      GREETING: hello
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost/"]
      interval: 30s
      retries: 3
    volumes: ["data:/data", "/srv/conf:/conf"]
  db:
    image: postgres:16
volumes:
  data: {}
`

func TestComposeSourcePlan(t *testing.T) {
	pass := "hunter2"
	data := strings.Replace(composeImportFixture, "DB_URL", "postgres://app:"+pass+"@db:5432/app", 1)
	d, err := ComposeSource{Data: []byte(data), Project: "shop"}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := BuildPlan(d, PlanOptions{})
	if len(p.Apps) != 1 || len(p.Databases) != 1 {
		t.Fatalf("apps=%d databases=%d", len(p.Apps), len(p.Databases))
	}
	app := p.Apps[0]
	var text strings.Builder
	for _, it := range p.Report.Items {
		text.WriteString(strings.Join(it.Reasons, "\n") + "\n" + strings.Join(it.Manual, "\n") + "\n")
	}
	report := text.String()
	cases := []struct {
		name string
		ok   bool
	}{
		{"app project", app.Project == "shop"},
		{"database project", p.Databases[0].Project == "shop"},
		{"exec health", app.Health != nil && app.Health.IntervalSeconds == 30 && app.Health.Exec[0] == "curl"},
		{"url password is a secret", app.Secrets["DATABASE_URL"] != "" && app.Env["DATABASE_URL"] == ""},
		{"reference is not stored", app.Secrets["API_TOKEN"] == "" && strings.Join(app.UnreadSecrets, ",") == "API_TOKEN"},
		{"literal env kept", app.Env["GREETING"] == "hello"},
		{"depends_on explained", strings.Contains(report, "depends_on (db)")},
		{"command explained", strings.Contains(report, "command and entrypoint")},
		{"privileged explained", strings.Contains(report, "privileged:")},
		{"bind mount flagged", strings.Contains(report, "bind mount /srv/conf")},
		{"database link offered", strings.Contains(report, "databases link db web")},
		{"no secret value in report", !strings.Contains(report, "hunter2")},
	}
	for _, c := range cases {
		if !c.ok {
			t.Errorf("%s failed\n%s", c.name, report)
		}
	}
}
