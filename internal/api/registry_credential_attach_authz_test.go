package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRegistryCredentialAttachNeedsInstanceAccess(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, c := range []store.RegistryCredential{
		{ID: "rc-a", Name: "a-pull", RegistryHost: "registry.example.com", Username: "u"},
		{ID: "rc-b", Name: "b-pull", RegistryHost: "registry.example.com", Username: "u"},
	} {
		if err := f.db.SaveRegistryCredential(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	admin := withCookie(loginTestSession(t, f.rt, f.db))
	dev := withCookie(f.cookies[store.TeamRoleDeveloper])
	put := func(who func(*http.Request), name string) (int, string) {
		return teamDo(t, f.rt, http.MethodPut, "/api/v1/apps/"+appA, `{"registry_credential":"`+name+`"}`, who)
	}

	if code, body := put(dev, "a-pull"); code != http.StatusBadRequest || !strings.Contains(body, "registry_credential_not_found") {
		t.Fatalf("team developer attach = %d %s, want the unknown-name answer", code, body)
	}
	if code, body := put(admin, "a-pull"); code != http.StatusOK {
		t.Fatalf("admin attach = %d %s", code, body)
	}
	// Keeping the credential the app already holds is not a new grant.
	if code, body := put(dev, "a-pull"); code != http.StatusOK {
		t.Fatalf("unchanged credential = %d %s", code, body)
	}
	if code, body := put(dev, "b-pull"); code != http.StatusBadRequest {
		t.Fatalf("switch to another credential = %d %s", code, body)
	}

	create := `{"name":"sneak","image":"registry.example.com/x:1","port":80,"project_id":"` + projA + `","registry_credential":"a-pull"}`
	if code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/apps", create, dev); code != http.StatusBadRequest || !strings.Contains(body, "registry_credential_not_found") {
		t.Fatalf("team developer create = %d %s", code, body)
	}
}

func TestRegistryCredentialTeamOptInByPolicy(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	if err := f.db.SaveRegistryCredential(ctx, store.RegistryCredential{ID: "rc-a", Name: "a-pull", RegistryHost: "registry.example.com", Username: "u"}); err != nil {
		t.Fatal(err)
	}
	dev := withCookie(f.cookies[store.TeamRoleDeveloper])
	put := func() int {
		code, _ := teamDo(t, f.rt, http.MethodPut, "/api/v1/apps/"+appA, `{"registry_credential":"a-pull"}`, dev)
		return code
	}
	if code := put(); code != http.StatusBadRequest {
		t.Fatalf("without a policy = %d, want 400", code)
	}
	policyID, err := store.NewPolicyID()
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"Statement":[{"Effect":"Allow","Action":["read:sensitive"],"Resource":["registry-credential:rc-a"]}]}`
	if err := f.db.SavePolicy(ctx, store.Policy{ID: policyID, Name: "team-cred", Document: doc}); err != nil {
		t.Fatal(err)
	}
	attachID, err := store.NewPolicyAttachmentID()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(ctx, attachID, policyID, store.PrincipalTypeUser, f.members[store.TeamRoleDeveloper].ID); err != nil {
		t.Fatal(err)
	}
	if code := put(); code != http.StatusOK {
		t.Fatalf("with an explicit allow = %d, want 200", code)
	}
}

func TestDeploySpecRegistryCredentialNeedsAccess(t *testing.T) {
	builder := &fakeBuilder{tag: "img:sha"}
	rt, db := newTestRouterWithBuilder(t, builder, newFakeFetch("/tmp/checkout", nil))
	ctx := context.Background()
	if err := db.SaveRegistryCredential(ctx, store.RegistryCredential{ID: "rc-a", Name: "a-pull", RegistryHost: "registry.example.com", Username: "u"}); err != nil {
		t.Fatal(err)
	}
	op := storeUserWithAbilitiesForTest(t, db, "deployer@instance.test", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, op.ID)
	body := `{"repo_url":"https://example.com/org/app.git","ref":"main","services":{"web":{"build":{"type":"image","image":"registry.example.com/x:1","registryCredential":"a-pull"},"port":80}}}`
	do := func() (int, string) {
		return teamDo(t, rt, http.MethodPost, "/api/v1/apps/myapp/deploy-spec", body, withCookie(cookie))
	}
	if code, out := do(); code != http.StatusBadRequest || !strings.Contains(out, "registry_credential_not_found") {
		t.Fatalf("spec naming a foreign credential = %d %s", code, out)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "myapp-web", Image: "registry.example.com/x:0", Port: 80, Replicas: 1, RegistryCredentialID: "rc-a"}); err != nil {
		t.Fatal(err)
	}
	if code, out := do(); code == http.StatusBadRequest && strings.Contains(out, "registry_credential_not_found") {
		t.Fatalf("an unchanged credential must pass the check: %d %s", code, out)
	}
}
