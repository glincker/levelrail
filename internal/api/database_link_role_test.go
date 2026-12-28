package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestLinkRoleNameAndCredentialRefs(t *testing.T) {
	if got := linkRoleName("My-Web.App"); got != "app_my_web_app" {
		t.Fatalf("role = %q", got)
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
