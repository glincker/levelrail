package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/awsx/awsxtest"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestCloudResourcesFeed_ScopedPartialAndNoSecrets(t *testing.T) {
	rt, db := awsServicesRouter(t, func(awsxtest.Call, int) awsxtest.Reply {
		return awsxtest.Reply{Body: `<R><volumeSet><item><volumeId>vol-1</volumeId></item><item><volumeId>vol-2</volumeId></item></volumeSet></R>`}
	})
	enableAWSFlag(t, rt, runtimesettings.KeyCloudGuardEBS)
	ctx := context.Background()
	// A reference with no stored secret makes this account unreachable while the others still answer.
	for _, a := range []store.CloudAccount{
		{ID: "aws-broken", Provider: "aws", AuthMethod: "static", DisplayName: "broken", CredentialRef: "missing-ref"},
		{ID: "azure-one", Provider: "azure", AuthMethod: "static", DisplayName: "azure"},
		{ID: "aws-hidden", Provider: "aws", AuthMethod: "static", DisplayName: "hidden"},
	} {
		if err := db.CreateCloudAccount(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveOrganization(ctx, store.Organization{ID: teamA, Name: teamA, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	u, err := rt.createLocalUserInTeam(ctx, "cr@team-a.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleDeveloper), teamA, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"aws-default", "aws-broken", "azure-one"} {
		g := store.CloudGrant{ID: "cg_res" + string(rune('a'+i)), AccountID: id, ResourceKind: store.CloudResourceAccount,
			PrincipalType: store.CloudPrincipalUser, PrincipalID: u.ID, Actions: []string{store.CloudActionView}}
		if err := db.UpsertCloudGrant(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	code, body := teamDo(t, rt, http.MethodGet, "/api/v1/cloud/resources", "", withCookie(sessionCookieForTest(t, rt, u.ID)))
	if code != http.StatusOK {
		t.Fatalf("resources = %d %s", code, body)
	}
	var out cloudResourcesResponse
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]cloudResourcesAccount{}
	for _, a := range out.Accounts {
		got[a.ID] = a
	}
	if _, ok := got["aws-hidden"]; ok || len(got) != 3 {
		t.Fatalf("caller must see only readable accounts, got %v", got)
	}
	if ok := got["aws-default"]; ok.Error != "" || ok.Resources == nil || ok.Resources.EBSVolumes == nil || *ok.Resources.EBSVolumes != 2 {
		t.Fatalf("healthy account = %+v", ok)
	}
	if bad := got["aws-broken"]; bad.Error == "" {
		t.Fatalf("failing account must carry an error, got %+v", bad)
	}
	if az := got["azure-one"]; !az.Supported || az.Error != cloudResourcesUnreachable {
		t.Fatalf("azure without a stored credential must be supported but unreadable, got %+v", az)
	}
	for _, leak := range []string{"AKIA", "secret_access_key", "missing-ref"} {
		if strings.Contains(body, leak) {
			t.Fatalf("response leaks %q: %s", leak, body)
		}
	}
}

func TestCloudResourcesFeed_RegionsPartialFailureAndCap(t *testing.T) {
	var seen sync.Map
	rt, db := awsServicesRouter(t, func(c awsxtest.Call, _ int) awsxtest.Reply {
		for _, r := range []string{"us-east-1", "eu-west-1", "ap-south-1"} {
			if strings.Contains(c.Auth, r) {
				seen.Store(r, true)
			}
		}
		if strings.Contains(c.Auth, "eu-west-1") {
			return awsxtest.Reply{Status: 500, Body: `<Error>AKIASECRETLEAK</Error>`}
		}
		return awsxtest.Reply{Body: `<R><volumeSet><item><volumeId>vol-1</volumeId></item></volumeSet></R>`}
	})
	enableAWSFlag(t, rt, runtimesettings.KeyCloudGuardEBS)
	ctx := context.Background()
	for k, v := range map[string]string{runtimesettings.KeyDashboardCloudRegions: `"allowed"`, runtimesettings.KeyDashboardCloudMaxRegions: "2"} {
		if _, err := rt.runtimeSettings.Set(ctx, k, json.RawMessage(v), "test"); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `{"allowed_regions":["us-east-1","eu-west-1","ap-south-1"]}`
	if err := db.CreateCloudAccount(ctx, store.CloudAccount{ID: "aws-multi", Provider: "aws", AuthMethod: "static", DisplayName: "multi", Config: json.RawMessage(cfg)}); err != nil {
		t.Fatal(err)
	}
	root := loginTestSession(t, rt, db)
	code, body := teamDo(t, rt, http.MethodGet, "/api/v1/cloud/resources", "", withCookie(root))
	if code != http.StatusOK {
		t.Fatalf("resources = %d %s", code, body)
	}
	var out cloudResourcesResponse
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	var row cloudResourcesAccount
	for _, a := range out.Accounts {
		if a.ID == "aws-multi" {
			row = a
		}
	}
	if len(row.Regions) != 2 || row.Regions[0].Error != "" || row.Regions[1].Error == "" {
		t.Fatalf("want one good and one failed region, got %+v", row.Regions)
	}
	if row.Error != "" || row.Resources == nil || row.Resources.EBSVolumes == nil || *row.Resources.EBSVolumes != 1 {
		t.Fatalf("sum must keep the answering region: %+v", row)
	}
	if _, ok := seen.Load("ap-south-1"); ok {
		t.Fatal("region cap must stop the third region from being called")
	}
	for _, leak := range []string{"AKIA", "SECRETLEAK", "secret_access_key"} {
		if strings.Contains(body, leak) {
			t.Fatalf("response leaks %q: %s", leak, body)
		}
	}
}
