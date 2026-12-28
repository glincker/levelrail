package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
)

// objectS3 is a path style S3 that lists, gets and puts objects in memory.
type objectS3 struct {
	mu      sync.Mutex
	objects map[string]string
}

func (f *objectS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Query().Has("list-type"):
		var b strings.Builder
		b.WriteString("<ListBucketResult><IsTruncated>false</IsTruncated>")
		// S3 lists in key order, so an exact key comes first under its own prefix.
		for _, k := range slices.Sorted(maps.Keys(f.objects)) {
			v := f.objects[k]
			if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
				_, _ = fmt.Fprintf(&b, "<Contents><Key>%s</Key><Size>%d</Size><LastModified>2026-01-01T00:00:00Z</LastModified></Contents>", k, len(v))
			}
		}
		b.WriteString("</ListBucketResult>")
		_, _ = w.Write([]byte(b.String()))
	case r.Method == http.MethodGet:
		_, _ = w.Write([]byte(f.objects[key]))
	case r.Method == http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		f.objects[key] = string(body)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func newBucketCopyEnv(t *testing.T) (e *storageEnv, fake *objectS3, from, to storageBucketResource) {
	t.Helper()
	e = newStorageEnv(t)
	fake = &objectS3{objects: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	res := e.do(t, http.MethodPost, "/api/v1/storage/destinations", `{"name":"copy","preset":"minio","endpoint":"`+srv.URL+`","bucket":"copy","access_key_id":"k","secret_access_key":"s"}`)
	var d storageDestinationResource
	if err := json.NewDecoder(res.Body).Decode(&d); err != nil || res.Code != http.StatusCreated {
		t.Fatalf("create destination = %d %v", res.Code, err)
	}
	secrets := &memSecrets{}
	_ = secrets.SetValue(context.Background(), store.BackupTargetSecretsKey(d.ID), "access_key_id", "k")
	_ = secrets.SetValue(context.Background(), store.BackupTargetSecretsKey(d.ID), "secret_access_key", "s")
	e.rt.SetStorage(StorageDeps{Options: e.db, Buckets: e.db, Clients: &objectstore.Resolver{Store: e.db, Secrets: secrets, MaxAttempts: 1}})
	for name, out := range map[string]*storageBucketResource{"source": &from, "target": &to} {
		rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"`+name+`","target_id":"`+d.ID+`"}`)
		if err := json.NewDecoder(rec.Body).Decode(out); err != nil || rec.Code != http.StatusCreated {
			t.Fatalf("create bucket = %d %v", rec.Code, err)
		}
	}
	fake.objects[from.Prefix+"new.txt"] = "new"
	fake.objects[from.Prefix+"clash.txt"] = "source"
	fake.objects[to.Prefix+"clash.txt"] = "kept-as-is"
	return e, fake, from, to
}

func copyBuckets(t *testing.T, e *storageEnv, from, body string) bucketCopyResource {
	t.Helper()
	rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets/"+from+"/copy", body)
	var out bucketCopyResource
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("copy = %d %v", rec.Code, err)
	}
	return out
}

// planAndCopy makes the plan first, as a run requires its hash.
func planAndCopy(t *testing.T, e *storageEnv, from, to string, overwrite bool) bucketCopyResource {
	t.Helper()
	plan := copyBuckets(t, e, from, fmt.Sprintf(`{"to":%q,"overwrite":%t,"dry_run":true}`, to, overwrite))
	return copyBuckets(t, e, from, fmt.Sprintf(`{"to":%q,"overwrite":%t,"plan_hash":%q}`, to, overwrite, plan.PlanHash))
}

func TestBucketCopyPlanThenRunNeverOverwritesByDefault(t *testing.T) {
	e, fake, from, to := newBucketCopyEnv(t)

	plan := copyBuckets(t, e, from.ID, `{"to":"`+to.ID+`","dry_run":true}`)
	if plan.Report != nil || plan.PlanHash == "" || plan.Plan.Missing != 1 || plan.Plan.DifferentSize != 1 || len(fake.objects) != 3 {
		t.Fatalf("plan = %+v, objects = %v", plan, fake.objects)
	}
	got := planAndCopy(t, e, from.ID, to.ID, false)
	if got.Report == nil || got.Report.Copied != 1 || got.Report.DifferCount != 1 || got.Report.Complete {
		t.Fatalf("report = %+v", got.Report)
	}
	if got.Report.Differ[0].Reason != copyNotOverwrite {
		t.Errorf("reason = %q", got.Report.Differ[0].Reason)
	}
	if fake.objects[to.Prefix+"new.txt"] != "new" || fake.objects[to.Prefix+"clash.txt"] != "kept-as-is" {
		t.Fatalf("objects = %v", fake.objects)
	}
	got = planAndCopy(t, e, from.ID, to.ID, true)
	if !got.Report.Complete || fake.objects[to.Prefix+"clash.txt"] != "source" {
		t.Fatalf("overwrite report = %+v, objects = %v", got.Report, fake.objects)
	}
}

func TestBucketCopyRunNeedsTheCurrentPlan(t *testing.T) {
	e, fake, from, to := newBucketCopyEnv(t)
	path := "/api/v1/storage/buckets/" + from.ID + "/copy"
	if rec := e.do(t, http.MethodPost, path, `{"to":"`+to.ID+`"}`); rec.Code != http.StatusPreconditionFailed {
		t.Errorf("no plan = %d", rec.Code)
	}
	plan := copyBuckets(t, e, from.ID, `{"to":"`+to.ID+`","dry_run":true}`)
	fake.objects[from.Prefix+"late.txt"] = "late"
	rec := e.do(t, http.MethodPost, path, `{"to":"`+to.ID+`","plan_hash":"`+plan.PlanHash+`"}`)
	if rec.Code != http.StatusPreconditionFailed || len(fake.objects) != 4 {
		t.Errorf("stale plan = %d, objects = %v", rec.Code, fake.objects)
	}
}

func TestCopyPlanHashBindsTheRequest(t *testing.T) {
	t.Parallel()
	a, b := store.StorageBucket{ID: "a"}, store.StorageBucket{ID: "b"}
	public := b
	public.Public = true
	base := copyPlanHash(a, b, false, nil, nil)
	for name, got := range map[string]string{
		"source":    copyPlanHash(b, b, false, nil, nil),
		"target":    copyPlanHash(a, a, false, nil, nil),
		"public":    copyPlanHash(a, public, false, nil, nil),
		"overwrite": copyPlanHash(a, b, true, nil, nil),
	} {
		if got == base {
			t.Errorf("%s does not change the hash", name)
		}
	}
}

func TestBucketCopyLeadingSlashNeverLandsOnAnotherKey(t *testing.T) {
	e, fake, from, to := newBucketCopyEnv(t)
	fake.objects[from.Prefix+"/new.txt"] = "evil"
	got := planAndCopy(t, e, from.ID, to.ID, false)
	if fake.objects[to.Prefix+"new.txt"] != "new" || got.Report.MissingCount != 1 || got.Report.Missing[0].Reason != copyUnsafeKey {
		t.Fatalf("report = %+v, objects = %v", got.Report, fake.objects)
	}
}

func TestCopyBucketWriteCaps(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code                   string
		key, body              string
		size                   int64
		maxObject, maxTotal, q int64
	}{
		{copyUnsafeKey, "/a", "x", 1, 10, 10, 0},
		{copyTooLarge, "a", "xxxx", 4, 3, 10, 0},
		{copyTotalLimit, "a", "xxxx", 4, 10, 3, 0},
		{copyOverQuota, "a", "xxxx", 4, 10, 10, 3},
		{copySizeMismatch, "a", "xxxx", 2, 10, 10, 0},
		{copySizeMismatch, "a", "x", 2, 10, 10, 0},
	} {
		c := &copyBucket{b: store.StorageBucket{QuotaBytes: tc.q}, maxObject: tc.maxObject, maxTotal: tc.maxTotal, sizes: map[string]int64{}, codes: map[string]string{}}
		if err := c.Write(context.Background(), tc.key, strings.NewReader(tc.body), tc.size); err == nil || c.codes[tc.key] != tc.code {
			t.Errorf("%s: err = %v, code = %q", tc.code, err, c.codes[tc.key])
		}
	}
}

func TestCopyBucketReservationHoldsCapsUntilSettled(t *testing.T) {
	t.Parallel()
	c := &copyBucket{b: store.StorageBucket{QuotaBytes: 5}, maxObject: 10, maxTotal: 10, sizes: map[string]int64{}, codes: map[string]string{}}
	done, code := c.reserve("a", 4)
	if code != "" {
		t.Fatalf("first reserve = %q", code)
	}
	if _, code := c.reserve("b", 4); code != copyOverQuota {
		t.Fatalf("second reserve = %q, want %q", code, copyOverQuota)
	}
	done(false)
	if _, code := c.reserve("b", 4); code != "" {
		t.Fatalf("reserve after a failed put = %q", code)
	}
}

func TestBucketCopyRefusals(t *testing.T) {
	e, _, from, to := newBucketCopyEnv(t)
	path := "/api/v1/storage/buckets/" + from.ID + "/copy"
	if rec := e.do(t, http.MethodPost, path, `{"to":"`+from.ID+`"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("same bucket = %d", rec.Code)
	}
	if rec := e.do(t, http.MethodPost, path, `{"to":"sb_missing"}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown target = %d", rec.Code)
	}
	assets, err := e.db.CreateStorageBucket(context.Background(), store.StorageBucket{ID: "sb_assets", Name: "assets", TargetID: from.TargetID, Prefix: "assets/", Purpose: store.StorageBucketPurposeAssets})
	if err != nil {
		t.Fatal(err)
	}
	if rec := e.do(t, http.MethodPost, path, `{"to":"`+assets.ID+`"}`); rec.Code != http.StatusNotFound {
		t.Errorf("asset bucket target = %d", rec.Code)
	}
	busy := bucketCopyBusyKey{e.rt, to.ID}
	bucketCopyRunning.Store(busy, true)
	if rec := e.do(t, http.MethodPost, path, `{"to":"`+to.ID+`"}`); rec.Code != http.StatusConflict {
		t.Errorf("busy target = %d", rec.Code)
	}
	bucketCopyRunning.Delete(busy)
	t.Setenv(envBucketCopyMaxObjects, "1")
	if rec := e.do(t, http.MethodPost, path, `{"to":"`+to.ID+`","dry_run":true}`); rec.Code != http.StatusConflict {
		t.Errorf("over the object limit = %d", rec.Code)
	}
}

func TestBucketCopyIsHeldForAgents(t *testing.T) {
	t.Parallel()
	if !isDestructiveAgentRequest(agentRequest{Method: http.MethodPost, Pattern: "POST /api/v1/storage/buckets/{id}/copy", Ability: AbilityWriteSensitive}) {
		t.Error("the copy route is not held")
	}
}
