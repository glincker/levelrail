package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// visibleFixture seeds one AWS account per case plus a default account that
// shares its key with the provider row, and a default team member with a token.
func visibleFixture(t *testing.T) (*teamFixture, string, string) {
	t.Helper()
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, id := range []string{"aws-granted", "aws-hidden", "aws-denied", "aws-default"} {
		bindingsMust(t, f.db.CreateCloudAccount(ctx, store.CloudAccount{ID: id, Provider: "aws", AuthMethod: methodAccessKey}))
	}
	bindingsMust(t, f.db.CreateCloudAccount(ctx, store.CloudAccount{ID: "aws-team", Provider: "aws", AuthMethod: methodAccessKey, TeamID: teamA}))
	bindingsMust(t, f.db.SaveNodeProviderConnection(ctx, store.NodeProviderConnection{Provider: "aws", Method: methodAccessKey}))
	bindingsMust(t, f.db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt1", Name: "nightly", Provider: "aws", Region: "us-east-1", Bucket: "b", CreatedAt: "2026-01-01T00:00:00Z"}))

	abilities := []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive}
	u, err := f.rt.createLocalUserInTeam(ctx, "admin@instance.test", "", teamMatrixPassword, abilities, store.DefaultTeamID, store.TeamRoleAdmin)
	bindingsMust(t, err)
	plain := "visible-member"
	bindingsMust(t, f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok-visible", Name: "tok-visible", TokenHash: hashToken(plain), Abilities: abilities, OwnerUserID: u.ID}))
	for _, id := range []string{"aws-granted", "aws-denied"} {
		bindingsMust(t, f.db.UpsertCloudGrant(ctx, store.CloudGrant{ID: "g-" + id, AccountID: id, ResourceKind: store.CloudResourceAccount,
			PrincipalType: store.CloudPrincipalUser, PrincipalID: u.ID, Actions: []string{store.CloudActionView}}))
	}
	bindingsMust(t, f.db.SavePolicy(ctx, store.Policy{ID: "pol-visible", Name: "deny",
		Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["` + cloudAccountResource("aws-denied").String() + `"]}]}`}))
	bindingsMust(t, f.db.AttachPolicy(ctx, "att-visible", "pol-visible", store.PrincipalTypeToken, "tok-visible"))
	return f, plain, testAdminTokenFor(t, f.db)
}

func compatibleRefsFor(t *testing.T, rt *Router, token string) string {
	t.Helper()
	rec := bindingsDo(t, rt, http.MethodGet, "/api/v1/connections/compatible?consumer=backup_target&provider=aws", token, "")
	var body struct {
		Candidates []struct {
			Ref string `json:"ref"`
		} `json:"candidates"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("compatible = %d %s", rec.Code, rec.Body.String())
	}
	refs := []string{}
	for _, c := range body.Candidates {
		refs = append(refs, c.Ref)
	}
	return strings.Join(refs, ",")
}

// The hub shows a cloud account only to callers the cloud account list shows it
// to, whatever scope its sidecar claims.
func TestConnectionsHideCloudAccountsWithoutAGrant(t *testing.T) {
	t.Parallel()
	f, member, root := visibleFixture(t)
	// An instance scope on the sidecar must not hide that a team owns the account.
	bindingsMust(t, f.db.UpsertConnectionMeta(context.Background(), store.ConnectionMeta{Ref: "cloudaccount:aws-team", ScopeType: store.ConnectionScopeInstance}))

	if got := strings.Join(connectionRefsFor(t, f.rt, member), ","); got != "backup:bt1,cloudaccount:aws-granted" {
		t.Errorf("member list = %q", got)
	}
	if got := compatibleRefsFor(t, f.rt, member); got != "cloudaccount:aws-granted,backup:bt1" && got != "backup:bt1,cloudaccount:aws-granted" {
		t.Errorf("member candidates = %q", got)
	}
	if got := connectionRefsFor(t, f.rt, root); len(got) != 7 {
		t.Errorf("root list = %v, want all 7", got)
	}
	for _, ref := range []string{"cloudaccount:aws-hidden", "cloudaccount:aws-denied", "cloudaccount:aws-team", "nodeprovider:aws"} {
		if rec := bindingsDo(t, f.rt, http.MethodGet, "/api/v1/connections/"+ref, member, ""); rec.Code != http.StatusNotFound {
			t.Errorf("get %s = %d, want 404", ref, rec.Code)
		}
		if rec := bindingsDo(t, f.rt, http.MethodPut, "/api/v1/connections/"+ref+"/meta", member, `{"expires_at":""}`); rec.Code != http.StatusNotFound {
			t.Errorf("meta %s = %d %s, want 404", ref, rec.Code, rec.Body.String())
		}
		if rec := bindingsDo(t, f.rt, http.MethodPost, "/api/v1/organizations/"+store.DefaultTeamID+"/bindings", member, `{"ref":"`+ref+`","role":"dns"}`); rec.Code != http.StatusNotFound {
			t.Errorf("bind %s = %d %s, want 404", ref, rec.Code, rec.Body.String())
		}
	}
	if rec := bindingsDo(t, f.rt, http.MethodGet, "/api/v1/connections/cloudaccount:aws-granted", member, ""); rec.Code != http.StatusOK {
		t.Errorf("granted get = %d, want 200", rec.Code)
	}
}

// Strict isolation hides backup targets from team callers here too.
func TestConnectionsHideBackupTargetsUnderStrictIsolation(t *testing.T) {
	t.Parallel()
	f, member, root := visibleFixture(t)
	if _, err := f.rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyOrgsStrictIsolation, json.RawMessage("true"), "test"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(connectionRefsFor(t, f.rt, member), ","); got != "cloudaccount:aws-granted" {
		t.Errorf("member list = %q", got)
	}
	if got := compatibleRefsFor(t, f.rt, member); got != "cloudaccount:aws-granted" {
		t.Errorf("member candidates = %q", got)
	}
	if rec := bindingsDo(t, f.rt, http.MethodGet, "/api/v1/connections/backup:bt1", member, ""); rec.Code != http.StatusNotFound {
		t.Errorf("member get = %d, want 404", rec.Code)
	}
	if rec := bindingsDo(t, f.rt, http.MethodGet, "/api/v1/connections/backup:bt1", root, ""); rec.Code != http.StatusOK {
		t.Errorf("root get = %d, want 200", rec.Code)
	}
}

// A token limited to one team must not read its owner's personal budget.
func TestVisibleBudgetHidesUserBudgetFromNarrowedCaller(t *testing.T) {
	t.Parallel()
	b := store.SpendBudget{ScopeType: store.SpendScopeUser, ScopeID: "u1"}
	who := spendRequester{ActorType: store.PrincipalTypeUser, ActorID: "u1", TeamIDs: []string{"t1"}}
	if !visibleBudget(false, b, who) {
		t.Error("the user cannot see their own budget")
	}
	who.Narrowed = true
	if visibleBudget(false, b, who) {
		t.Error("a team limited token sees the user budget")
	}
	if !visibleBudget(true, b, who) {
		t.Error("root lost the user budget")
	}
}
