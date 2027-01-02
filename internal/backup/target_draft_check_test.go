package backup

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeDraftS3 answers path style bucket and object calls for key GOOD in region eu-one and bucket bkt.
type fakeDraftS3 struct {
	mu       sync.Mutex
	objects  map[string]string
	denyPut  bool
	requests int
}

func (f *fakeDraftS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	auth := r.Header.Get("Authorization")
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case !strings.Contains(auth, "Credential=GOOD/"):
		w.WriteHeader(http.StatusForbidden)
	case !strings.Contains(auth, "/eu-one/s3/"):
		w.WriteHeader(http.StatusBadRequest)
	case bucket != "bkt":
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodPut && f.denyPut:
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "ok\r\n") {
			b = []byte("ok")
		}
		f.objects[key] = string(b)
	case r.Method == http.MethodGet && key != "":
		_, _ = io.WriteString(w, f.objects[key])
	case r.Method == http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	}
}

func draftDest(endpoint string) Destination {
	return Destination{Provider: "custom", Endpoint: endpoint, Region: "eu-one", Bucket: "bkt", AccessKeyID: "GOOD", SecretAccessKey: "topsecretvalue"}
}

func TestCheckDraftS3(t *testing.T) {
	t.Parallel()
	fake := &fakeDraftS3{objects: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + l.Addr().String()
	_ = l.Close()

	tests := []struct {
		name         string
		mutate       func(*Destination)
		deny         bool
		blockPrivate bool
		step, field  string
		code         string
	}{
		{name: "passes"},
		{name: "wrong key", mutate: func(d *Destination) { d.AccessKeyID = "BAD" }, step: CheckStepSignIn, field: "secret_access_key", code: "sign_in_refused"},
		{name: "wrong bucket", mutate: func(d *Destination) { d.Bucket = "nope" }, step: CheckStepSignIn, field: "bucket", code: "bucket_missing"},
		{name: "wrong region", mutate: func(d *Destination) { d.Region = "us-two" }, step: CheckStepSignIn, field: "region", code: "region_wrong"},
		{name: "unreachable", mutate: func(d *Destination) { d.Endpoint = dead }, step: CheckStepReach, field: "endpoint", code: "no_answer"},
		{name: "read only key", deny: true, step: CheckStepWrite, field: "secret_access_key", code: "not_allowed_write"},
		{name: "private address refused", blockPrivate: true, step: CheckStepReach, field: "endpoint", code: "address_private"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake.mu.Lock()
			fake.denyPut, fake.requests = tc.deny, 0
			fake.mu.Unlock()
			d := draftDest(srv.URL)
			if tc.mutate != nil {
				tc.mutate(&d)
			}
			rep := (&TargetTester{}).CheckDraft(context.Background(), d, !tc.blockPrivate)

			if rep.OK != (tc.step == "") {
				t.Fatalf("ok = %v, report = %+v", rep.OK, rep)
			}
			failed := ""
			for _, s := range rep.Steps {
				if s.Status == CheckFailed {
					failed = s.Name
				}
			}
			if failed != tc.step {
				t.Fatalf("failed step = %q, want %q (%+v)", failed, tc.step, rep)
			}
			if rep.Code != tc.code {
				t.Fatalf("code = %q, want %q", rep.Code, tc.code)
			}
			if tc.field != "" && rep.Fields[tc.field] == "" {
				t.Fatalf("no message on %q: %+v", tc.field, rep.Fields)
			}
			for _, text := range append([]string{rep.Fields[tc.field]}, rep.Message) {
				if strings.Contains(text, "127.0.0.1") || strings.Contains(text, "topsecretvalue") {
					t.Fatalf("leaked: %q", text)
				}
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.objects) != 0 {
				t.Fatalf("test object left behind: %v", fake.objects)
			}
			if tc.blockPrivate && fake.requests != 0 {
				t.Fatalf("refused address still got %d requests", fake.requests)
			}
		})
	}
}

func TestCheckDraftWithoutObjectStoreForNonS3(t *testing.T) {
	t.Parallel()
	rep := (&TargetTester{}).CheckDraft(context.Background(), Destination{Endpoint: "local://", Bucket: "x"}, false)
	if rep.OK || rep.Message == "" {
		t.Fatalf("report = %+v", rep)
	}
}

// The wired tester is Routed: every non S3 kind is tested through it.
func TestCheckDraftThroughRoutedStorage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tester := &TargetTester{Tester: Routed{LocalRoot: root}}
	rep := tester.CheckDraft(context.Background(), Destination{Endpoint: LocalEndpointScheme, Bucket: "x"}, false)
	if !rep.OK {
		t.Fatalf("report = %+v", rep)
	}
	left, err := os.ReadDir(filepath.Join(root, "x"))
	if err != nil || len(left) != 0 {
		t.Fatalf("left %v, err %v", left, err)
	}
	probe, err := Routed{LocalRoot: root}.Probe(context.Background(), Destination{Endpoint: LocalEndpointScheme, Bucket: "x"})
	if err != nil || probe.FreeBytes == nil || *probe.FreeBytes <= 0 {
		t.Fatalf("probe = %+v, err %v", probe, err)
	}
}
