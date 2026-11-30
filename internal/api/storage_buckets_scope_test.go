package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const (
	bucketScopeTeam    = "org_bkt_tenant"
	bucketScopeProject = "proj_bkt_tenant"
	bucketScopeApp     = "t-web"
	bucketScopeApp2    = "t-api"
)

type bucketScopeEnv struct {
	*storageEnv
	destID                  string
	tenantBucket, appBucket string
	looseBucket             string
}

func (e *bucketScopeEnv) as(t *testing.T, c *http.Cookie, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, target, body))
	return rec
}

func (e *bucketScopeEnv) createBucket(t *testing.T, body string) string {
	t.Helper()
	rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", body)
	var b storageBucketResource
	if err := json.NewDecoder(rec.Body).Decode(&b); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create bucket = %d %v", rec.Code, err)
	}
	return b.ID
}

func (e *bucketScopeEnv) user(t *testing.T, email string, abilities []string, teamID, role string) *http.Cookie {
	t.Helper()
	u, err := e.rt.createLocalUserInTeam(context.Background(), email, "", teamMatrixPassword, abilities, teamID, role)
	if err != nil {
		t.Fatal(err)
	}
	return sessionCookieForTest(t, e.rt, u.ID)
}

// newBucketScopeEnv has a tenant team owning two apps, a bucket bound to a
// tenant app, one bound to a default team app and one bound to nothing.
func newBucketScopeEnv(t *testing.T) *bucketScopeEnv {
	t.Helper()
	se, d := newBucketEnv(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(se.db.SaveOrganization(ctx, store.Organization{ID: bucketScopeTeam, Name: bucketScopeTeam, CreatedAt: "2026-10-01T00:00:00Z"}))
	must(se.db.SaveProject(ctx, store.Project{ID: bucketScopeProject, Name: bucketScopeProject, CreatedAt: "2026-10-01T00:00:00Z"}))
	must(se.db.SetProjectOrganization(ctx, bucketScopeProject, bucketScopeTeam))
	for _, app := range []string{bucketScopeApp, bucketScopeApp2} {
		must(se.db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "nginx:1", Port: 80}))
		must(se.db.UpdateServiceProject(ctx, app, bucketScopeProject))
	}
	e := &bucketScopeEnv{storageEnv: se, destID: d.ID}
	e.tenantBucket = e.createBucket(t, `{"name":"tenant-files","target_id":"`+d.ID+`","app_name":"`+bucketScopeApp+`"}`)
	e.appBucket = e.createBucket(t, `{"name":"web-files","target_id":"`+d.ID+`","app_name":"web"}`)
	e.looseBucket = e.createBucket(t, `{"name":"loose-files","target_id":"`+d.ID+`"}`)
	for _, id := range []string{e.tenantBucket, e.appBucket} {
		if rec := e.do(t, http.MethodPut, "/api/v1/storage/buckets/"+id+"/objects?key=a.txt", "hello"); rec.Code != http.StatusCreated {
			t.Fatalf("seed upload = %d: %s", rec.Code, rec.Body.String())
		}
	}
	return e
}

var fullInstanceAbilities = []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive}

func TestStorageBucketScope_DefaultMemberCannotReachTenantBucket(t *testing.T) {
	e := newBucketScopeEnv(t)
	member := e.user(t, "member@default.test", fullInstanceAbilities, "", "")
	base := "/api/v1/storage/buckets/" + e.tenantBucket
	ops := []struct{ name, method, path, body string }{
		{"get", http.MethodGet, base, ""},
		{"list objects", http.MethodGet, base + "/objects", ""},
		{"download", http.MethodGet, base + "/objects/download?key=a.txt", ""},
		{"presign get", http.MethodPost, base + "/presign", `{"key":"a.txt","method":"GET"}`},
		{"presign put", http.MethodPost, base + "/presign", `{"key":"b.txt","method":"PUT"}`},
		{"upload", http.MethodPut, base + "/objects?key=b.txt", "x"},
		{"delete object", http.MethodDelete, base + "/objects?key=a.txt", ""},
		{"make public", http.MethodPatch, base, `{"public":true}`},
		{"purge", http.MethodDelete, base + "?purge=true", ""},
	}
	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			rec := e.as(t, member, op.method, op.path, op.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s %s = %d, want 404: %s", op.method, op.path, rec.Code, rec.Body.String())
			}
		})
	}
	b, err := e.db.GetStorageBucket(context.Background(), e.tenantBucket)
	if err != nil || b.Public {
		t.Fatalf("tenant bucket after refused calls = %+v %v", b, err)
	}
	if _, ok := e.srv.Data(b.Prefix + "a.txt"); !ok {
		t.Fatal("tenant object was deleted")
	}
	rec := e.as(t, member, http.MethodGet, "/api/v1/storage/buckets", "")
	if strings.Contains(rec.Body.String(), e.tenantBucket) {
		t.Fatalf("bucket list shows a tenant bucket: %s", rec.Body.String())
	}

	// The default team's own bucket and root keep working.
	own := "/api/v1/storage/buckets/" + e.appBucket
	if rec := e.as(t, member, http.MethodGet, own+"/objects", ""); rec.Code != http.StatusOK {
		t.Fatalf("own bucket list = %d", rec.Code)
	}
	if rec := e.as(t, member, http.MethodPost, own+"/presign", `{"key":"b.txt","method":"PUT"}`); rec.Code != http.StatusOK {
		t.Fatalf("own bucket presign put = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(t, http.MethodGet, base+"/objects", ""); rec.Code != http.StatusOK {
		t.Fatalf("root tenant bucket list = %d", rec.Code)
	}
}

func TestStorageBucketScope_PresignPutNeedsWrite(t *testing.T) {
	e := newBucketScopeEnv(t)
	reader := e.user(t, "reader@default.test", []string{AbilityRead, AbilityReadSensitive}, "", "")
	for _, id := range []string{e.appBucket, e.looseBucket} {
		path := "/api/v1/storage/buckets/" + id + "/presign"
		if rec := e.as(t, reader, http.MethodPost, path, `{"key":"a.txt","method":"PUT"}`); rec.Code != http.StatusForbidden {
			t.Fatalf("presign put with read only = %d, want 403: %s", rec.Code, rec.Body.String())
		}
		if rec := e.as(t, reader, http.MethodPost, path, `{"key":"a.txt","method":"GET"}`); rec.Code != http.StatusOK {
			t.Fatalf("presign get with read:sensitive = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func TestStorageBucketScope_TenantBindNeedsOwnership(t *testing.T) {
	e := newBucketScopeEnv(t)
	tenant := e.user(t, "owner@tenant.test", store.TeamRoleAbilities(store.TeamRoleOwner), bucketScopeTeam, store.TeamRoleOwner)
	ctx := context.Background()
	for _, id := range []string{e.appBucket, e.looseBucket} {
		rec := e.as(t, tenant, http.MethodPut, "/api/v1/apps/"+bucketScopeApp+"/buckets/"+id, `{"env_prefix":"STOLEN"}`)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("bind foreign bucket %s = %d, want 404: %s", id, rec.Code, rec.Body.String())
		}
	}
	bindings, err := e.db.ListStorageBucketBindings(ctx, bucketScopeApp)
	if err != nil || len(bindings) != 1 || bindings[0].Bucket.ID != e.tenantBucket {
		t.Fatalf("tenant app bindings = %+v %v", bindings, err)
	}
	if rec := e.as(t, tenant, http.MethodPut, "/api/v1/apps/"+bucketScopeApp+"/storage", `{"storage_target_id":"`+e.destID+`"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("tenant attach destination = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if svc, err := e.db.GetDesiredService(ctx, bucketScopeApp); err != nil || svc.StorageTargetID != "" {
		t.Fatalf("tenant app storage target = %q %v", svc.StorageTargetID, err)
	}

	// The owning team may share its own bucket with its other app.
	if rec := e.as(t, tenant, http.MethodPut, "/api/v1/apps/"+bucketScopeApp2+"/buckets/"+e.tenantBucket, ""); rec.Code != http.StatusOK {
		t.Fatalf("bind own bucket = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(t, http.MethodPut, "/api/v1/apps/"+bucketScopeApp+"/buckets/"+e.looseBucket, `{"env_prefix":"LOOSE"}`); rec.Code != http.StatusOK {
		t.Fatalf("root bind = %d: %s", rec.Code, rec.Body.String())
	}
}
