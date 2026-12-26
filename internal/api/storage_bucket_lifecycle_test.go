package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/objectstore"
)

func TestBucketLifecycleRunAppliesPrefixRulesWithoutBucketAge(t *testing.T) {
	e, d := newBucketEnv(t)
	sweeper, ok := e.rt.storage.BucketSweeper.(*objectstore.BucketSweeper)
	if !ok {
		t.Fatal("unexpected sweeper type")
	}
	sweeper.Lifecycle = e.db
	rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"files","target_id":"`+d.ID+`"}`)
	var b storageBucketResource
	if err := json.NewDecoder(rec.Body).Decode(&b); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %v", rec.Code, err)
	}
	path := "/api/v1/storage/buckets/" + b.ID + "/lifecycle"

	if rec := e.do(t, http.MethodPost, path+"/run", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("run without rules = %d, want 400", rec.Code)
	}
	if rec := e.do(t, http.MethodPut, path, `{"rules":[{"id":"tmp","prefix":"tmp/","expire_after_days":7,"enabled":true}]}`); rec.Code != http.StatusOK {
		t.Fatalf("put = %d: %s", rec.Code, rec.Body.String())
	}
	old := time.Now().AddDate(0, 0, -30)
	e.srv.Put(b.Prefix+"tmp/old.txt", []byte("x"), old)
	e.srv.Put(b.Prefix+"keep/old.txt", []byte("x"), old)

	rec = e.do(t, http.MethodPost, path+"/run", "")
	var res objectstore.SweepResult
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil || rec.Code != http.StatusOK || res.Deleted != 1 {
		t.Fatalf("run = %d %+v %v", rec.Code, res, err)
	}
	if _, ok := e.srv.Data(b.Prefix + "tmp/old.txt"); ok {
		t.Fatal("prefix rule was not applied")
	}
	if _, ok := e.srv.Data(b.Prefix + "keep/old.txt"); !ok {
		t.Fatal("object outside the rule prefix deleted")
	}
}

func TestBucketLifecycleRulesAndDryRun(t *testing.T) {
	e, d := newBucketEnv(t)
	rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"files","target_id":"`+d.ID+`"}`)
	var b storageBucketResource
	if err := json.NewDecoder(rec.Body).Decode(&b); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %v", rec.Code, err)
	}
	path := "/api/v1/storage/buckets/" + b.ID + "/lifecycle"

	for name, body := range map[string]string{
		"zero days":    `{"rules":[{"prefix":"tmp/","expire_after_days":0,"enabled":true}]}`,
		"bad id":       `{"rules":[{"id":"Bad Id","expire_after_days":3,"enabled":true}]}`,
		"duplicate id": `{"rules":[{"id":"a","expire_after_days":3},{"id":"a","expire_after_days":4}]}`,
	} {
		if rec := e.do(t, http.MethodPut, path, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400: %s", name, rec.Code, rec.Body.String())
		}
	}
	tooMany := `{"rules":[` + strings.Repeat(`{"expire_after_days":1},`, 20) + `{"expire_after_days":1}]}`
	if rec := e.do(t, http.MethodPut, path, tooMany); rec.Code != http.StatusBadRequest {
		t.Errorf("over max rules: status %d, want 400", rec.Code)
	}

	rec = e.do(t, http.MethodPut, path, `{"rules":[{"id":"tmp","prefix":"tmp/","expire_after_days":7,"enabled":true},{"prefix":"off/","expire_after_days":1,"enabled":false}]}`)
	var got bucketLifecycleResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil || rec.Code != http.StatusOK || len(got.Rules) != 2 || got.Rules[0].ID != "tmp" || got.Rules[1].ID == "" || got.MaxRules == 0 {
		t.Fatalf("put = %d %+v %v", rec.Code, got, err)
	}

	old := time.Now().AddDate(0, 0, -30)
	e.srv.Put(b.Prefix+"tmp/old.txt", []byte("x"), old)
	e.srv.Put(b.Prefix+"tmp/new.txt", []byte("x"), time.Now())
	e.srv.Put(b.Prefix+"off/old.txt", []byte("x"), old)
	e.srv.Put("other-bucket/tmp/old.txt", []byte("x"), old)
	rec = e.do(t, http.MethodPost, path+"/dry-run", "")
	var dry bucketLifecycleDryRunResource
	if err := json.NewDecoder(rec.Body).Decode(&dry); err != nil || rec.Code != http.StatusOK || len(dry.Matches) != 1 || dry.Matches[0].Key != "tmp/old.txt" || dry.Truncated {
		t.Fatalf("dry-run = %d %+v %v", rec.Code, dry, err)
	}
	if _, ok := e.srv.Data(b.Prefix + "tmp/old.txt"); !ok {
		t.Fatal("dry run deleted an object")
	}
	if rec := e.do(t, http.MethodGet, path, ""); rec.Code != http.StatusOK {
		t.Fatalf("get = %d", rec.Code)
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/storage/buckets/bkt_none/lifecycle", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown bucket = %d, want 404", rec.Code)
	}
}
