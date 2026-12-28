package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestLinkRoleNameAndCredentialRefs(t *testing.T) {
	if got := linkRoleName("My-Web.App"); !strings.HasPrefix(got, "app_my_web_app_") {
		t.Fatalf("role = %q", got)
	}
	const long = "a-very-long-application-name-that-goes-on-and-on"
	for _, pair := range [][2]string{{"my-app", "my.app"}, {long + "-1", long + "-2"}} {
		if linkRoleName(pair[0]) == linkRoleName(pair[1]) {
			t.Fatalf("%v share the role %q", pair, linkRoleName(pair[0]))
		}
	}
	if got := linkRoleName("a-very-long-application-name-that-goes-on-and-on"); len(got) > linkRoleNameMax {
		t.Fatalf("role too long: %q", got)
	}
	svc := &store.DesiredService{DatabaseEnv: map[string]store.DatabaseEnvRef{
		"DB_URL":  {Database: "main", Field: "url"},
		"DB_HOST": {Database: "main", Field: "host"},
		"OTHER":   {Database: "x", Field: "url"},
	}}
	got := credentialRefs(svc, "main")
	if len(got) != 1 || got[0] != "DB_URL" {
		t.Fatalf("refs = %v", got)
	}
}

func TestLinkLoginChangesTheRightsOfAnExistingRole(t *testing.T) {
	rt, db, fake := newAccessTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.secrets = &traceSecrets{values: map[string]string{}}
	ctx := context.Background()
	role := linkRoleName("web")
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Port: 80,
		DatabaseEnv: map[string]store.DatabaseEnvRef{"DB_URL": {Database: "main", Field: "url", Login: role}}}); err != nil {
		t.Fatal(err)
	}
	post := func(preset string) {
		t.Helper()
		fake.scripts, fake.outs = nil, []string{role + ",t,f,f,f,f,5,,0\n"}
		if rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/links/login", `{"app":"web","preset":"`+preset+`"}`); rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", preset, rec.Code, rec.Body)
		}
	}
	recorded := func() string {
		t.Helper()
		rec, err := db.GetDatabaseAccessUser(ctx, "main", role)
		if err != nil || rec == nil {
			t.Fatalf("record = %+v %v", rec, err)
		}
		return rec.Preset
	}
	post("read_write")
	post("read_only")
	if all := strings.Join(fake.scripts, "\n"); !strings.Contains(all, "REVOKE ALL PRIVILEGES ON ALL TABLES") || strings.Contains(all, "INSERT") || strings.Contains(all, "PASSWORD") {
		t.Fatalf("scripts =\n%s", all)
	}
	if got := recorded(); got != "read_only" {
		t.Fatalf("recorded rights = %q", got)
	}
	post("read_only")
	if len(fake.scripts) != 0 {
		t.Fatalf("nothing to change, yet ran %v", fake.scripts)
	}
}
