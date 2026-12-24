package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dataexport"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestAzureBackupTarget_CreateAndRefusals(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouterWithBackupSecrets(t, &fakeBackupSecretsSetter{})
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	body := func(endpoint, extra string) string {
		return `{"name":"az","provider":"azure","bucket":"backups","endpoint":"` + endpoint +
			`","access_key_id":"acct","secret_access_key":"a2V5"` + extra + `}`
	}

	for name, bad := range map[string]string{
		"private host": body("https://127.0.0.1", ""),
		"stored form":  body("azure+https://203.0.113.10", ""),
		"ftp scheme":   body("ftp://203.0.113.10", ""),
		"sas token":    body("https://203.0.113.10/?sig=abc", ""),
		"incremental":  body("https://203.0.113.10", `,"incremental_volumes":true`),
	} {
		if rec := call(http.MethodPost, "/api/v1/backup-targets", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, body = %s", name, rec.Code, rec.Body.String())
		}
	}

	rec := call(http.MethodPost, "/api/v1/backup-targets", body("https://203.0.113.10", ""))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got backupTargetResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Provider != "azure" || got.Endpoint != "https://203.0.113.10" {
		t.Errorf("resource = %+v", got)
	}
	stored, err := db.GetBackupTarget(context.Background(), got.ID)
	if err != nil || stored.Endpoint != store.AzureEndpointScheme+"https://203.0.113.10" {
		t.Fatalf("stored = %+v, err = %v", stored, err)
	}
	if secure, _ := backupTransport(stored); !secure || endpointHost(stored.Endpoint) != "203.0.113.10" {
		t.Errorf("secure = %v, host = %q", secure, endpointHost(stored.Endpoint))
	}

	rec = call(http.MethodPost, "/api/v1/databases/main/pitr", `{"base_backup_target_id":"`+got.ID+`"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Azure Blob") {
		t.Errorf("pitr: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	_, _, err = (&objectstore.Resolver{Store: db}).Config(context.Background(), got.ID)
	if err != objectstore.ErrBlobDestination { //nolint:errorlint // returned unwrapped
		t.Errorf("resolver err = %v", err)
	}
}

// newS3OnlyEnv wires every feature that needs S3 storage, with one S3 target and one app named web.
func newS3OnlyEnv(t *testing.T) (*storageEnv, string) {
	t.Helper()
	e, d := newBuildCacheEnv(t)
	deps := *e.rt.storage
	resolver := &objectstore.Resolver{Store: e.db, Secrets: &memSecrets{}, MaxAttempts: 1}
	deps.Archive, deps.Clients, deps.Policy, deps.Buckets, deps.AssetBuckets = e.db, resolver, e.db, e.db, e.db
	e.rt.SetStorage(deps)
	e.rt.SetDataExport(dataexport.NewService(dataexport.Deps{Store: e.db, Secrets: &exportTestSecrets{m: map[string]string{}}, Brand: "plat"}))
	return e, d.ID
}

func TestNonS3Target_RefusedByS3OnlyFeatures(t *testing.T) {
	e, s3 := newS3OnlyEnv(t)
	ctx := context.Background()
	if rec := e.do(t, http.MethodPost, "/api/v1/export/destinations", `{"name":"ok","kind":"audit_s3","options":{"storage_target_id":"`+s3+`"}}`); rec.Code != http.StatusCreated {
		t.Fatalf("s3 export: %d %s", rec.Code, rec.Body.String())
	}
	exports, err := e.db.ListExportDestinations(ctx)
	if err != nil || len(exports) != 1 {
		t.Fatalf("exports = %d, %v", len(exports), err)
	}
	for id, endpoint := range map[string]string{
		"az": store.AzureEndpointScheme + "https://203.0.113.10", "dav": store.WebDAVEndpointScheme + "https://203.0.113.10",
		"ssh": store.SFTPEndpointScheme + "203.0.113.10:22",
	} {
		if err := e.db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: store.BackupProviderCustom, Endpoint: endpoint, Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		// Bound before the check existed.
		if _, err := e.db.CreateStorageBucket(ctx, store.StorageBucket{ID: "old" + id, Name: "old" + id, TargetID: id, Prefix: "old" + id + "/"}); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]struct{ method, path, body string }{
			"app storage":     {http.MethodPut, "/api/v1/apps/web/storage", `{"storage_target_id":"` + id + `"}`},
			"bucket":          {http.MethodPost, "/api/v1/storage/buckets", `{"name":"up` + id + `","target_id":"` + id + `"}`},
			"bucket bind":     {http.MethodPut, "/api/v1/apps/web/buckets/old" + id, `{}`},
			"asset bucket":    {http.MethodPost, "/api/v1/assets/buckets", `{"name":"media` + id + `","target_id":"` + id + `"}`},
			"build cache":     {http.MethodPut, "/api/v1/build-cache", `{"app_name":"web","target_id":"` + id + `"}`},
			"log archive":     {http.MethodPut, "/api/v1/log-archive/policy", `{"app_name":"web","target_id":"` + id + `"}`},
			"log dump":        {http.MethodPost, "/api/v1/log-archive/dump", `{"app_name":"web","target_id":"` + id + `","from":"2026-08-14T00:00:00Z","to":"2026-08-14T01:00:00Z"}`},
			"archive default": {http.MethodPut, "/api/v1/storage/defaults/archives", `{"target_id":"` + id + `"}`},
			"export create":   {http.MethodPost, "/api/v1/export/destinations", `{"name":"x` + id + `","kind":"audit_s3","options":{"storage_target_id":"` + id + `"}}`},
			"export update":   {http.MethodPatch, "/api/v1/export/destinations/" + exports[0].ID, `{"options":{"storage_target_id":"` + id + `"}}`},
		} {
			rec := e.do(t, c.method, c.path, c.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "S3 compatible") {
				t.Errorf("%s on %s: status = %d, body = %s", name, id, rec.Code, rec.Body.String())
			}
		}
		if rec := e.do(t, http.MethodPut, "/api/v1/storage/defaults/backups", `{"target_id":"`+id+`"}`); rec.Code != http.StatusOK {
			t.Errorf("backups default on %s: status = %d, body = %s", id, rec.Code, rec.Body.String())
		}
	}
}

func TestUpdateBackupTarget_InUseOverS3CannotBecomeAzure(t *testing.T) {
	const azure = `{"name":"az","provider":"azure","bucket":"backups","endpoint":"https://203.0.113.10","access_key_id":"acct","secret_access_key":"a2V5"}`
	for name, attach := range map[string]struct{ method, path, body string }{
		"app storage":  {http.MethodPut, "/api/v1/apps/web/storage", `{"storage_target_id":"%s"}`},
		"bucket":       {http.MethodPost, "/api/v1/storage/buckets", `{"name":"uploads","target_id":"%s"}`},
		"log archive":  {http.MethodPut, "/api/v1/log-archive/policy", `{"app_name":"web","target_id":"%s"}`},
		"build cache":  {http.MethodPut, "/api/v1/build-cache", `{"app_name":"web","target_id":"%s"}`},
		"default":      {http.MethodPut, "/api/v1/storage/defaults/archives", `{"target_id":"%s"}`},
		"audit export": {http.MethodPost, "/api/v1/export/destinations", `{"name":"a","kind":"audit_s3","options":{"storage_target_id":"%s"}}`},
		"unused":       {},
	} {
		t.Run(name, func(t *testing.T) {
			e, id := newS3OnlyEnv(t)
			secrets := &memSecrets{}
			e.rt.backupSecrets = secrets
			want := http.StatusOK
			if attach.method != "" {
				want = http.StatusConflict
				if rec := e.do(t, attach.method, attach.path, strings.ReplaceAll(attach.body, "%s", id)); rec.Code >= 300 {
					t.Fatalf("attach: status = %d, body = %s", rec.Code, rec.Body.String())
				}
			}
			if rec := e.do(t, http.MethodPut, "/api/v1/backup-targets/"+id, azure); rec.Code != want {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, want, rec.Body.String())
			}
			// The refusal must come before the new key is stored under the S3 target.
			key, _ := secrets.Resolve(context.Background(), store.BackupTargetSecretsKey(id), "secret_access_key")
			if (key != "") != (want == http.StatusOK) {
				t.Errorf("azure key stored = %v with status %d", key != "", want)
			}
		})
	}
}

func TestUpdateBackupTarget_UsedByAzureRefusingFeaturesCannotBecomeAzure(t *testing.T) {
	const azure = `{"name":"az","provider":"azure","bucket":"backups","endpoint":"https://203.0.113.10","access_key_id":"acct","secret_access_key":"a2V5"}`
	base := func(id, target, started string) string {
		return `INSERT INTO base_backup_history (id, database_name, target_id, object_key, status, started_at) VALUES ('` + id + `', 'main', '` + target + `', 'k', 'succeeded', '` + started + `')`
	}
	const other = `INSERT INTO backup_targets (id, name, provider, bucket, created_at) VALUES ('other', 'o', 'aws', 'b', 'now')`
	const dr = `INSERT OR IGNORE INTO control_plane_dr_settings (id) VALUES (1)`
	for name, c := range map[string]struct {
		seed []string
		want int
	}{
		"dumps only":           {[]string{`UPDATE desired_databases SET backup_target_id = '%s'`}, http.StatusOK},
		"pitr on own target":   {[]string{`UPDATE desired_databases SET backup_target_id = '%s', pitr_enabled = 1`}, http.StatusConflict},
		"base backup schedule": {[]string{`UPDATE desired_databases SET base_backup_target_id = '%s', base_backup_schedule = '0 3 * * *'`}, http.StatusConflict},
		"latest base backup":   {[]string{other, `UPDATE desired_databases SET pitr_enabled = 1`, base("b1", "other", "2026-08-01T00:00:00Z"), base("b2", "%s", "2026-08-02T00:00:00Z")}, http.StatusConflict},
		"older base backup":    {[]string{other, `UPDATE desired_databases SET pitr_enabled = 1`, base("b1", "%s", "2026-08-01T00:00:00Z"), base("b2", "other", "2026-08-02T00:00:00Z")}, http.StatusOK},
		"oplog":                {[]string{`UPDATE desired_databases SET oplog_target_id = '%s'`}, http.StatusConflict},
		"dr":                   {[]string{dr, `UPDATE control_plane_dr_settings SET target_id = '%s'`}, http.StatusConflict},
		"dr escrow":            {[]string{dr, `UPDATE control_plane_dr_settings SET escrow_target_id = '%s'`}, http.StatusConflict},
		"dr copy":              {[]string{dr, `UPDATE control_plane_dr_settings SET copy_target_id = '%s'`}, http.StatusConflict},
		"standby from env":     {nil, http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			e, id := newS3OnlyEnv(t)
			seedPostgresDatabaseForAPI(t, e.db)
			if c.seed == nil {
				e.rt.runtimeSettings = runtimesettings.New(e.db, func(k string) (string, bool) { return id, k == "APP_CONTROL_PLANE_STANDBY_TARGET" })
			}
			for _, q := range c.seed {
				if _, err := e.db.ExecContext(context.Background(), strings.ReplaceAll(q, "%s", id)); err != nil {
					t.Fatalf("seed %q: %v", q, err)
				}
			}
			if rec := e.do(t, http.MethodPut, "/api/v1/backup-targets/"+id, azure); rec.Code != c.want {
				t.Errorf("status = %d, want %d, body = %s", rec.Code, c.want, rec.Body.String())
			} else if pitrBlocked := name == "pitr on own target" || name == "base backup schedule" || name == "latest base backup"; pitrBlocked != strings.Contains(rec.Body.String(), "pitr disable") {
				t.Errorf("pitr remedy named = %v, body = %s", !pitrBlocked, rec.Body.String())
			}
		})
	}
}

// changingTargets runs change once, right after the first load of a target.
type changingTargets struct {
	*store.DB
	change func()
}

func (c *changingTargets) GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error) {
	t, err := c.DB.GetBackupTarget(ctx, id)
	if f := c.change; f != nil {
		c.change = nil
		f()
	}
	return t, err
}

func TestUpdateBackupTarget_ChecksTheTargetAsItIsUnderTheLock(t *testing.T) {
	e, _ := newS3OnlyEnv(t)
	ctx := context.Background()
	if err := e.db.SaveBackupTarget(ctx, store.BackupTarget{ID: "t1", Name: "t1", Provider: store.BackupProviderCustom, Endpoint: store.WebDAVEndpointScheme + "https://203.0.113.10", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	e.rt.backupTargets = &changingTargets{DB: e.db, change: func() {
		if err := e.db.UpdateBackupTarget(ctx, "t1", "t1", store.BackupProviderAWS, "", "", "data"); err != nil {
			t.Error(err)
		}
		if err := e.db.UpdateServiceStorageTarget(ctx, "web", "t1"); err != nil {
			t.Error(err)
		}
	}}
	rec := e.do(t, http.MethodPut, "/api/v1/backup-targets/t1", `{"name":"az","provider":"azure","bucket":"backups","endpoint":"https://203.0.113.10","access_key_id":"acct","secret_access_key":"a2V5"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
