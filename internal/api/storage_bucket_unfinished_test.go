package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
)

// multipartS3 answers only the multipart calls; keys maps an upload id to its key.
type multipartS3 struct {
	mu          sync.Mutex
	keys        map[string]string
	started     map[string]time.Time
	aborted     []string
	partAt      map[string]time.Time
	unsupported bool
	denyAbort   bool
}

func (f *multipartS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	fail := func(status int, code string) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code></Error>", code)
	}
	switch {
	case f.unsupported:
		fail(http.StatusNotImplemented, "NotImplemented")
	case r.Method == http.MethodGet && q.Has("uploads"):
		var b strings.Builder
		b.WriteString("<ListMultipartUploadsResult><IsTruncated>false</IsTruncated>")
		for id, key := range f.keys {
			if strings.HasPrefix(key, q.Get("prefix")) {
				_, _ = fmt.Fprintf(&b, "<Upload><Key>%s</Key><UploadId>%s</UploadId><Initiated>%s</Initiated></Upload>", key, id, f.started[id].UTC().Format(time.RFC3339))
			}
		}
		b.WriteString("</ListMultipartUploadsResult>")
		_, _ = w.Write([]byte(b.String()))
	case r.Method == http.MethodGet && q.Has("uploadId"):
		at, ok := f.partAt[q.Get("uploadId")]
		if !ok {
			at = f.started[q.Get("uploadId")]
		}
		_, _ = fmt.Fprintf(w, "<ListPartsResult><IsTruncated>false</IsTruncated><Part><PartNumber>1</PartNumber><Size>7</Size><LastModified>%s</LastModified></Part></ListPartsResult>", at.UTC().Format(time.RFC3339))
	case r.Method == http.MethodDelete && q.Has("uploadId"):
		if f.denyAbort {
			fail(http.StatusForbidden, "AccessDenied")
			return
		}
		id := q.Get("uploadId")
		f.aborted = append(f.aborted, id)
		delete(f.keys, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		fail(http.StatusBadRequest, "InvalidRequest")
	}
}

func newUnfinishedEnv(t *testing.T) (*storageEnv, *multipartS3, string) {
	t.Helper()
	e := newStorageEnv(t)
	fake := &multipartS3{keys: map[string]string{}, started: map[string]time.Time{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	res := e.do(t, http.MethodPost, "/api/v1/storage/destinations", `{"name":"parts","preset":"minio","endpoint":"`+srv.URL+`","bucket":"parts","access_key_id":"k","secret_access_key":"s"}`)
	var d storageDestinationResource
	if err := json.NewDecoder(res.Body).Decode(&d); err != nil || res.Code != http.StatusCreated {
		t.Fatalf("create destination = %d %v", res.Code, err)
	}
	// The destination's keys went to the env's own secret store, so the resolver needs its own.
	secrets := &memSecrets{}
	_ = secrets.SetValue(context.Background(), store.BackupTargetSecretsKey(d.ID), "access_key_id", "k")
	_ = secrets.SetValue(context.Background(), store.BackupTargetSecretsKey(d.ID), "secret_access_key", "s")
	e.rt.SetStorage(StorageDeps{Options: e.db, Buckets: e.db, Clients: &objectstore.Resolver{Store: e.db, Secrets: secrets, MaxAttempts: 1}})
	rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"uploads","target_id":"`+d.ID+`"}`)
	var b storageBucketResource
	if err := json.NewDecoder(rec.Body).Decode(&b); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create bucket = %d %v", rec.Code, err)
	}
	add := func(id, key string, age time.Duration) {
		fake.keys[id], fake.started[id] = key, time.Now().Add(-age)
	}
	add("old", b.Prefix+"old.bin", 30*24*time.Hour)
	add("new", b.Prefix+"new.bin", time.Hour)
	add("other", "buckets/elsewhere/x.bin", 30*24*time.Hour)
	return e, fake, "/api/v1/storage/buckets/" + b.ID + "/unfinished"
}

func TestBucketUnfinishedListAndRemove(t *testing.T) {
	e, fake, path := newUnfinishedEnv(t)

	var list bucketUnfinishedResource
	rec := e.do(t, http.MethodGet, path, "")
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list = %d %v", rec.Code, err)
	}
	if !list.Supported || len(list.Uploads) != 2 || list.Bytes != 14 {
		t.Fatalf("list = %+v, want this bucket's two uploads only", list)
	}

	body := `{"uploads":[{"key":"old.bin","upload_id":"old"},{"key":"new.bin","upload_id":"new"},{"key":"../elsewhere/x.bin","upload_id":"other"},{"key":"x.bin","upload_id":"other"}]}`
	var out removeBucketUnfinishedResource
	rec = e.do(t, http.MethodPost, path+"/remove", body)
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("remove = %d %v", rec.Code, err)
	}
	var got []string
	for _, r := range out.Results {
		got = append(got, r.Result+":"+r.Reason)
	}
	want := "removed: skipped:too_young skipped:unsafe_key skipped:gone"
	if strings.Join(got, " ") != want || len(fake.aborted) != 1 || fake.aborted[0] != "old" {
		t.Fatalf("results = %v, aborted = %v", got, fake.aborted)
	}
}

func TestBucketUnfinishedKeepsRunningUpload(t *testing.T) {
	e, fake, path := newUnfinishedEnv(t)
	fake.partAt = map[string]time.Time{"old": time.Now().Add(-time.Minute)}

	var list bucketUnfinishedResource
	rec := e.do(t, http.MethodGet, path, "")
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	for _, u := range list.Uploads {
		if u.OldEnough {
			t.Errorf("%s offered for removal although it received data recently or is new", u.Key)
		}
	}
	var out removeBucketUnfinishedResource
	rec = e.do(t, http.MethodPost, path+"/remove", `{"uploads":[{"key":"old.bin","upload_id":"old"}]}`)
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil || len(out.Results) != 1 ||
		out.Results[0].Reason != "too_young" || len(fake.aborted) != 0 {
		t.Fatalf("remove = %+v %v, aborted = %v", out, err, fake.aborted)
	}
}

func TestBucketUnfinishedRefusals(t *testing.T) {
	e, fake, path := newUnfinishedEnv(t)
	one := `{"uploads":[{"key":"old.bin","upload_id":"old"}]}`

	if rec := e.do(t, http.MethodPost, path+"/remove", `{"older_than_seconds":3600,"uploads":[{"key":"old.bin","upload_id":"old"}]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("age under the minimum = %d, want 400", rec.Code)
	}
	if rec := e.do(t, http.MethodPost, path+"/remove", `{"uploads":[]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("nothing named = %d, want 400", rec.Code)
	}

	token := "unfinished-agent"
	if err := e.db.SaveAPIToken(t.Context(), store.APIToken{ID: "agent", Name: "agent", AgentName: "bot", TokenHash: hashToken(token), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, path+"/remove", one, token))
	if rec.Code != http.StatusForbidden {
		t.Errorf("agent remove = %d, want 403", rec.Code)
	}

	fake.denyAbort = true
	var out removeBucketUnfinishedResource
	res := e.do(t, http.MethodPost, path+"/remove", `{"uploads":[{"key":"old.bin","upload_id":"old"},{"key":"old.bin","upload_id":"old"}]}`)
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.Removed != 0 ||
		out.Results[0].Reason != "permission" || out.Results[1].Reason != "stopped" {
		t.Errorf("permission refusal = %+v %v, want to stop at the first", out, err)
	}

	fake.unsupported = true
	var list bucketUnfinishedResource
	res = e.do(t, http.MethodGet, path, "")
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil || res.Code != http.StatusOK || list.Supported {
		t.Errorf("unsupported provider = %d %+v %v, want supported false", res.Code, list, err)
	}
	if len(fake.aborted) != 0 {
		t.Errorf("aborted = %v, want none", fake.aborted)
	}
}
