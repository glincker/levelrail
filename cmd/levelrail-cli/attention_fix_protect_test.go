package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAttentionFix_Protect(t *testing.T) {
	item := func(kind, subject, params string) string {
		return `{"items":[{"id":"` + kind + `:` + subject + `","kind":"` + kind + `","subject":"` + subject + `","severity":"warning","params":{` + params + `}}]}`
	}
	cert := map[string]string{
		"GET /api/v1/attention/feed":                             item("domain_cert_failed", "a.example.com", `"app":"web"`),
		"POST /api/v1/apps/web/domains/a.example.com/cert/renew": `{}`,
	}
	protect := map[string]string{
		"GET /api/v1/attention/feed":       item("backup_unprotected", "resources", ""),
		"POST /api/v1/backups/protect-all": `{"plan":[{"kind":"database","name":"db1"}],"done":[{"kind":"database","name":"db1"}],"schedule":"0 3 * * *"}`,
	}
	restore := map[string]string{
		"GET /api/v1/attention/feed":   item("backup_restore_unproven", "apps", ""),
		"GET /api/v1/backups/drills":   `[]`,
		"GET /api/v1/backups/coverage": `{"resources":[{"kind":"volume","app_name":"web","name":"data","proof_state":"never","last_backup_id":"b1"}]}`,
		"POST /api/v1/backups/drills":  `{"id":"d1"}`,
	}
	for name, tc := range map[string]struct {
		id     string
		routes map[string]string
		args   []string
		writes int
		ok     bool
		want   string
	}{
		"cert needs --yes":       {"domain_cert_failed:a.example.com", cert, nil, 0, false, "--yes"},
		"cert requested":         {"domain_cert_failed:a.example.com", cert, []string{"--yes"}, 1, true, "certificate requested"},
		"cert dry run":           {"domain_cert_failed:a.example.com", cert, []string{"--dry-run"}, 0, true, "nothing changed"},
		"protect dry run plans":  {"backup_unprotected:resources", protect, []string{"--dry-run", "--target", "t1"}, 1, true, "db1"},
		"protect applies":        {"backup_unprotected:resources", protect, []string{"--yes", "--target", "t1"}, 2, true, "1 resource(s) protected"},
		"restore dry run":        {"backup_restore_unproven:apps", restore, []string{"--dry-run"}, 0, true, "web/data"},
		"restore starts a drill": {"backup_restore_unproven:apps", restore, []string{"--yes"}, 1, true, "1 restore test(s) started"},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			url := actionServer(t, tc.routes, &seen)
			args := append([]string{"attention", "fix", tc.id, "--api-url", url, "--token", "t"}, tc.args...)
			code, out, errOut := runCLI(args...)
			writes := 0
			for _, s := range seen {
				if strings.HasPrefix(s, "POST ") {
					writes++
				}
			}
			if writes != tc.writes || (code == exitOK) != tc.ok || !strings.Contains(out+errOut, tc.want) {
				t.Fatalf("code %d writes %d out %q err %q seen %v", code, writes, out, errOut, seen)
			}
		})
	}
}

func TestRestoreTestResources(t *testing.T) {
	got, err := restoreTestResources([]apiclient.CoverageRowResource{
		{Kind: "database", Name: "pg", ProofState: "never", ProofApps: []string{"web", "api"}},
		{Kind: "database", Name: "loose", ProofState: "never"},
		{Kind: "volume", AppName: "web", Name: "data", ProofState: "proven"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range got {
		names = append(names, r.app+"/"+r.name)
	}
	if want := "api/pg web/data web/pg"; strings.Join(names, " ") != want {
		t.Fatalf("got %v, want %s", names, want)
	}
	if _, err := restoreTestResources([]apiclient.CoverageRowResource{{Kind: "volume"}}); err == nil {
		t.Fatal("a server without proof_state must be refused")
	}
}
