package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func newConnectionTargetEnv(t *testing.T) (*Router, *store.DB, *memSecrets) {
	t.Helper()
	db, mem := openTestDB(t), &memSecrets{}
	rt := NewRouter(discardLogger(), testBrand(), db, WithBackupSecrets(mem))
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	bindingsMust(t, db.CreateCloudAccount(ctx, store.CloudAccount{ID: "prod", Provider: "aws", DisplayName: "prod", CredentialRef: "cloud-account/prod"}))
	bindingsMust(t, mem.SetValue(ctx, "cloud-account/prod", store.NodeProviderTokenEnvKey, `{"access_key_id":"AKPROD","secret_access_key":"accountsecret"}`))
	return rt, db, mem
}

const awsFromProd = `{"name":"n","provider":"aws","region":"us-east-1","bucket":"b1","use_connection":"cloudaccount:prod"}`

func TestBackupTargetFromConnectionStoresOnlyTheReference(t *testing.T) {
	t.Parallel()
	rt, db, mem := newConnectionTargetEnv(t)
	root := testAdminTokenFor(t, db)

	rec := bindingsDo(t, rt, http.MethodPost, "/api/v1/backup-targets", root, awsFromProd)
	var got backupTargetResource
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &got))
	if rec.Code != http.StatusCreated || !got.UsesConnection || got.ConnectionRef != "cloudaccount:prod" || !slices.Contains(got.Warnings, "full_account_key") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	for k, v := range mem.m {
		if strings.HasPrefix(k, "backup-target/") && (strings.Contains(v, "AKPROD") || strings.Contains(v, "accountsecret")) {
			t.Errorf("%s holds a copy of the key", k)
		}
	}
	resolver := &objectstore.Resolver{Store: db, Secrets: mem}
	cfg, _, err := resolver.Config(context.Background(), got.ID)
	if err != nil || cfg.AccessKeyID != "AKPROD" || cfg.SecretAccessKey != "accountsecret" {
		t.Fatalf("resolved key id %q, err %v", cfg.AccessKeyID, err)
	}

	// A key sent later replaces the reference.
	rec = bindingsDo(t, rt, http.MethodPut, "/api/v1/backup-targets/"+got.ID, root,
		`{"name":"n","provider":"aws","region":"us-east-1","bucket":"b1","access_key_id":"OWN","secret_access_key":"ownsecret"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"uses_connection":false`) {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
}

func TestBackupTargetFromConnectionRejects(t *testing.T) {
	t.Parallel()
	rt, db, _ := newConnectionTargetEnv(t)
	root := testAdminTokenFor(t, db)
	// Every general ability, but no grant on the account.
	noGrant := seedMatrixToken(t, db, "no-grant", []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive})
	noRead := seedMatrixToken(t, db, "no-read", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	bindingsMust(t, db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bt1", Name: "old", Provider: "aws", Bucket: "x", CreatedAt: "2026-01-01T00:00:00Z"}))

	for name, tc := range map[string]struct {
		token, body string
		want        int
	}{
		"no cloud account grant":         {noGrant, awsFromProd, http.StatusNotFound},
		"cannot read connections":        {noRead, awsFromProd, http.StatusNotFound},
		"unknown connection":             {root, strings.Replace(awsFromProd, ":prod", ":nope", 1), http.StatusNotFound},
		"key and connection":             {root, strings.Replace(awsFromProd, "{", `{"access_key_id":"A","secret_access_key":"S",`, 1), http.StatusBadRequest},
		"endpoint outside the provider":  {root, strings.Replace(awsFromProd, "{", `{"endpoint":"https://evil.example",`, 1), http.StatusBadRequest},
		"other provider":                 {root, strings.Replace(awsFromProd, `"aws"`, `"r2","endpoint":"https://a.r2.cloudflarestorage.com"`, 1), http.StatusBadRequest},
		"source target without a key":    {root, strings.Replace(awsFromProd, "cloudaccount:prod", "backup:bt1", 1), http.StatusBadRequest},
		"provider without S3 style keys": {root, strings.Replace(awsFromProd, `"aws"`, `"local"`, 1), http.StatusBadRequest},
	} {
		rec := bindingsDo(t, rt, http.MethodPost, "/api/v1/backup-targets", tc.token, tc.body)
		if rec.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", name, rec.Code, rec.Body.String(), tc.want)
		}
	}

	rec := bindingsDo(t, rt, http.MethodPost, "/api/v1/backup-targets", root, awsFromProd)
	var made backupTargetResource
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &made))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	path := "/api/v1/backup-targets/" + made.ID
	if rec := bindingsDo(t, rt, http.MethodPut, path, noGrant, `{"name":"n","provider":"aws","region":"us-east-1","bucket":"other"}`); rec.Code != http.StatusNotFound {
		t.Errorf("repoint without a grant = %d, want 404", rec.Code)
	}
	if rec := bindingsDo(t, rt, http.MethodGet, path, noGrant, ""); !strings.Contains(rec.Body.String(), `"uses_connection":true`) || strings.Contains(rec.Body.String(), "cloudaccount:prod") {
		t.Errorf("view without a grant = %s", rec.Body.String())
	}
}

func TestBackupTargetLendingItsKeyCannotBeDeleted(t *testing.T) {
	t.Parallel()
	rt, db, mem := newConnectionTargetEnv(t)
	root := testAdminTokenFor(t, db)
	ctx := context.Background()
	bindingsMust(t, db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt1", Name: "old", Provider: "aws", Bucket: "x", CreatedAt: "2026-01-01T00:00:00Z"}))
	bindingsMust(t, mem.SetValue(ctx, "backup-target/bt1", "access_key_id", "A"))
	bindingsMust(t, mem.SetValue(ctx, "backup-target/bt1", "secret_access_key", "S"))

	body := strings.Replace(awsFromProd, "cloudaccount:prod", "backup:bt1", 1)
	if rec := bindingsDo(t, rt, http.MethodPost, "/api/v1/backup-targets", root, body); rec.Code != http.StatusCreated {
		t.Fatalf("borrow = %d %s", rec.Code, rec.Body.String())
	}
	if rec := bindingsDo(t, rt, http.MethodDelete, "/api/v1/backup-targets/bt1", root, ""); rec.Code != http.StatusConflict {
		t.Errorf("delete of a lending target = %d, want 409", rec.Code)
	}
}

func TestBackupTargetCannotBorrowFromHiddenTarget(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx, mem := context.Background(), &memSecrets{}
	f.rt.backupSecrets = mem
	bindingsMust(t, f.db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt1", Name: "old", Provider: "aws", Bucket: "x", CreatedAt: "2026-01-01T00:00:00Z"}))
	bindingsMust(t, mem.SetValue(ctx, "backup-target/bt1", "access_key_id", "A"))
	bindingsMust(t, mem.SetValue(ctx, "backup-target/bt1", "secret_access_key", "S"))
	abilities := []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive}
	u, err := f.rt.createLocalUserInTeam(ctx, "borrower@instance.test", "", teamMatrixPassword, abilities, store.DefaultTeamID, store.TeamRoleAdmin)
	bindingsMust(t, err)
	bindingsMust(t, f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok-borrow", Name: "tok-borrow", TokenHash: hashToken("borrow-member"), Abilities: abilities, OwnerUserID: u.ID}))

	body := strings.Replace(awsFromProd, "cloudaccount:prod", "backup:bt1", 1)
	if rec := bindingsDo(t, f.rt, http.MethodPost, "/api/v1/backup-targets", "borrow-member", body); rec.Code != http.StatusCreated {
		t.Fatalf("borrow without strict isolation = %d %s", rec.Code, rec.Body.String())
	}
	_, err = f.rt.runtimeSettings.Set(ctx, runtimesettings.KeyOrgsStrictIsolation, json.RawMessage("true"), "test")
	bindingsMust(t, err)
	if rec := bindingsDo(t, f.rt, http.MethodPost, "/api/v1/backup-targets", "borrow-member", body); rec.Code != http.StatusNotFound {
		t.Errorf("borrow under strict isolation = %d %s, want 404", rec.Code, rec.Body.String())
	}
	const rename = `{"name":"renamed","provider":"aws","region":"us-east-1","bucket":"x"}`
	if rec := bindingsDo(t, f.rt, http.MethodPut, "/api/v1/backup-targets/bt1", "borrow-member", rename); rec.Code != http.StatusNotFound {
		t.Errorf("update under strict isolation = %d %s, want 404", rec.Code, rec.Body.String())
	}
}

func TestBackupTargetDeleteTestProbeHiddenUnderStrictIsolation(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	bindingsMust(t, f.db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt1", Name: "old", Provider: "aws", Bucket: "x", CreatedAt: "2026-01-01T00:00:00Z"}))
	abilities := []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive}
	u, err := f.rt.createLocalUserInTeam(ctx, "member@instance.test", "", teamMatrixPassword, abilities, store.DefaultTeamID, store.TeamRoleAdmin)
	bindingsMust(t, err)
	bindingsMust(t, f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok-member", Name: "tok-member", TokenHash: hashToken("strict-member"), Abilities: abilities, OwnerUserID: u.ID}))
	_, err = f.rt.runtimeSettings.Set(ctx, runtimesettings.KeyOrgsStrictIsolation, json.RawMessage("true"), "test")
	bindingsMust(t, err)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/backup-targets/bt1/test"},
		{http.MethodPost, "/api/v1/backup-targets/bt1/probe"},
		{http.MethodDelete, "/api/v1/backup-targets/bt1"},
	} {
		if rec := bindingsDo(t, f.rt, tc.method, tc.path, "strict-member", ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d %s, want 404", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	if _, err := f.db.GetBackupTarget(ctx, "bt1"); err != nil {
		t.Errorf("target gone after hidden delete: %v", err)
	}
}

// seedBorrowingTarget stores a target the way create does, with only a reference to a connection.
func seedBorrowingTarget(t *testing.T, db *store.DB, mem *memSecrets, id, ref string) {
	t.Helper()
	ctx := context.Background()
	bindingsMust(t, db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: "aws", Region: "us-east-1", Bucket: "b1", CreatedAt: "2026-01-01T00:00:00Z"}))
	bindingsMust(t, mem.SetValue(ctx, store.BackupTargetSecretsKey(id), objectstore.ConnectionRefKey, ref))
}

func TestStorageDestinationUpdateGuardsBorrowedKey(t *testing.T) {
	t.Parallel()
	rt, db, mem := newConnectionTargetEnv(t)
	rt.SetStorage(StorageDeps{Options: db, Archive: db})
	root := testAdminTokenFor(t, db)
	noGrant := seedMatrixToken(t, db, "no-grant", []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive})
	seedBorrowingTarget(t, db, mem, "bt1", "cloudaccount:prod")

	const ownKey = `,"access_key_id":"OWN","secret_access_key":"ownsecret"}`
	for _, tc := range []struct {
		name, token, body string
		want              int
	}{
		{"rename without a grant", noGrant, `{"name":"renamed","preset":"aws","region":"us-east-1","bucket":"b1"}`, http.StatusOK},
		{"other bucket without a grant", noGrant, `{"name":"n","preset":"aws","region":"us-east-1","bucket":"other"}`, http.StatusNotFound},
		{"other region without a grant", noGrant, `{"name":"n","preset":"aws","region":"eu-west-1","bucket":"b1"}`, http.StatusNotFound},
		{"other bucket with access", root, `{"name":"n","preset":"aws","region":"us-east-1","bucket":"other"}`, http.StatusOK},
		{"other endpoint without a key", root, `{"name":"n","preset":"custom","endpoint":"https://s3.example.com","region":"us-east-1","bucket":"b1"}`, http.StatusBadRequest},
		{"other endpoint with its own key", root, `{"name":"n","preset":"custom","endpoint":"https://s3.example.com","region":"us-east-1","bucket":"b1"` + ownKey, http.StatusOK},
	} {
		if rec := bindingsDo(t, rt, http.MethodPut, "/api/v1/storage/destinations/bt1", tc.token, tc.body); rec.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

func TestCloudAccountLendingItsKeyNeedsForceToDelete(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ account, ref string }{
		"account":                           {"prod", "cloudaccount:prod"},
		"default account by provider alias": {store.DefaultCloudAccountID("aws"), "nodeprovider:aws"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db, mem := newConnectionTargetEnv(t)
			root := testAdminTokenFor(t, db)
			if tc.account != "prod" {
				bindingsMust(t, db.CreateCloudAccount(context.Background(), store.CloudAccount{ID: tc.account, Provider: "aws", DisplayName: "default"}))
			}
			seedBorrowingTarget(t, db, mem, "nightly", tc.ref)

			path := "/api/v1/cloud-accounts/" + tc.account
			if rec := bindingsDo(t, rt, http.MethodDelete, path, root, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "nightly") {
				t.Fatalf("delete = %d %s, want 409 naming the target", rec.Code, rec.Body.String())
			}
			if rec := bindingsDo(t, rt, http.MethodDelete, path+"?force=true", root, ""); rec.Code != http.StatusNoContent {
				t.Fatalf("forced delete = %d %s, want 204", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestBackupTargetUpdateUseConnection(t *testing.T) {
	t.Parallel()
	rt, db, _ := newConnectionTargetEnv(t)
	mem := useSealedBackupSecrets(t, rt, db)
	root := testAdminTokenFor(t, db)
	noGrant := seedMatrixToken(t, db, "no-grant", []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive})
	ctx := context.Background()
	bindingsMust(t, db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt1", Name: "old", Provider: "aws", Region: "us-east-1", Bucket: "b1", CreatedAt: "2026-01-01T00:00:00Z"}))
	bindingsMust(t, mem.SetValue(ctx, "backup-target/bt1", "access_key_id", "OWN"))
	bindingsMust(t, mem.SetValue(ctx, "backup-target/bt1", "secret_access_key", "ownsecret"))

	const path = "/api/v1/backup-targets/bt1"
	const body = `{"name":"old","provider":"aws","region":"us-east-1","bucket":"b1","use_connection":"cloudaccount:prod"}`
	for name, tc := range map[string]struct {
		token, body string
		want        int
	}{
		"no cloud account grant":    {noGrant, body, http.StatusNotFound},
		"key and connection":        {root, strings.Replace(body, "{", `{"access_key_id":"A","secret_access_key":"S",`, 1), http.StatusBadRequest},
		"endpoint outside provider": {root, strings.Replace(body, "{", `{"endpoint":"https://evil.example",`, 1), http.StatusBadRequest},
		"own key as the source":     {root, strings.Replace(body, "cloudaccount:prod", "backup:bt1", 1), http.StatusBadRequest},
	} {
		if rec := bindingsDo(t, rt, http.MethodPut, path, tc.token, tc.body); rec.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", name, rec.Code, rec.Body.String(), tc.want)
		}
	}
	bucket := `INSERT INTO storage_buckets (id, name, target_id, prefix, created_at) VALUES ('b1', 'media', 'bt1', 'p/', 'now')`
	if _, err := db.ExecContext(ctx, bucket); err != nil {
		t.Fatal(err)
	}
	if rec := bindingsDo(t, rt, http.MethodPut, path, root, body); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "media") {
		t.Errorf("switch with a bucket = %d %s, want 409 naming it", rec.Code, rec.Body.String())
	}
	if v, err := mem.Resolve(ctx, "backup-target/bt1", "access_key_id"); err != nil || v != "OWN" {
		t.Fatalf("a refused update dropped the stored key: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM storage_buckets`); err != nil {
		t.Fatal(err)
	}

	rec := bindingsDo(t, rt, http.MethodPut, path, root, body)
	var got backupTargetResource
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &got))
	if rec.Code != http.StatusOK || !got.UsesConnection || got.ConnectionRef != "cloudaccount:prod" || !slices.Contains(got.Warnings, "full_account_key") {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	cfg, _, err := (&objectstore.Resolver{Store: db, Secrets: mem}).Config(ctx, "bt1")
	if err != nil || cfg.AccessKeyID != "AKPROD" || cfg.SecretAccessKey != "accountsecret" {
		t.Fatalf("resolved key id %q, err %v", cfg.AccessKeyID, err)
	}
}

// useSealedBackupSecrets swaps in the real secrets manager, which a switch needs for its transaction.
func useSealedBackupSecrets(t *testing.T, rt *Router, db *store.DB) *secrets.Manager {
	t.Helper()
	mk, err := secrets.GenerateMasterKey()
	bindingsMust(t, err)
	mgr := secrets.NewManager(db, mk)
	rt.backupSecrets = mgr
	bindingsMust(t, mgr.SetValue(context.Background(), "cloud-account/prod", store.NodeProviderTokenEnvKey, `{"access_key_id":"AKPROD","secret_access_key":"accountsecret"}`))
	return mgr
}

func TestBackupTargetSwitchAndBorrowNeverBothWin(t *testing.T) {
	t.Parallel()
	rt, db, _ := newConnectionTargetEnv(t)
	mgr := useSealedBackupSecrets(t, rt, db)
	root := testAdminTokenFor(t, db)
	ctx := context.Background()
	bindingsMust(t, db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bt1", Name: "old", Provider: "aws", Region: "us-east-1", Bucket: "b1", CreatedAt: "2026-01-01T00:00:00Z"}))
	bindingsMust(t, mgr.SetValue(ctx, "backup-target/bt1", "access_key_id", "OWN"))
	bindingsMust(t, mgr.SetValue(ctx, "backup-target/bt1", "secret_access_key", "ownsecret"))

	var wg sync.WaitGroup
	var borrow, change int
	wg.Go(func() {
		borrow = bindingsDo(t, rt, http.MethodPost, "/api/v1/backup-targets", root, strings.Replace(awsFromProd, "cloudaccount:prod", "backup:bt1", 1)).Code
	})
	wg.Go(func() {
		change = bindingsDo(t, rt, http.MethodPut, "/api/v1/backup-targets/bt1", root, awsFromProd).Code
	})
	wg.Wait()
	if (borrow == http.StatusCreated) == (change == http.StatusOK) {
		t.Fatalf("borrow = %d, switch = %d, want exactly one to win", borrow, change)
	}
}
