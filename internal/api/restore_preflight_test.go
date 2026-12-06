package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/store"
)

const preflightSecret = "s3cr3t-access-value-do-not-leak"

type fakeS3 struct {
	mu      sync.Mutex
	methods []string
	cipher  []byte
	deny    bool
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.methods = append(f.methods, r.Method)
	f.mu.Unlock()
	const base = "cp-backups/inst-aa/2026/01/02/20260102T030405Z"
	switch {
	case f.deny:
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<Error><Code>SignatureDoesNotMatch</Code><Message>"+preflightSecret+"</Message></Error>")
	case r.URL.Query().Get("list-type") == "2":
		_, _ = io.WriteString(w, "<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>"+base+".db.age</Key><Size>10</Size></Contents><Contents><Key>"+base+".json</Key><Size>10</Size></Contents></ListBucketResult>")
	case strings.HasSuffix(r.URL.Path, ".json"):
		_, _ = io.WriteString(w, `{"manifest_version":1,"install_id":"inst-aa","key":"k","sha256":"a","plain_sha256":"b","size_bytes":1,"plain_size_bytes":1,"schema_version":1}`)
	default:
		_, _ = w.Write(f.cipher)
	}
}

func preflightFixture(t *testing.T) (*Router, *store.DB, *fakeS3, map[string]any) {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	var cipher bytes.Buffer
	enc, err := age.Encrypt(&cipher, id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = enc.Write([]byte("payload"))
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	s3 := &fakeS3{cipher: cipher.Bytes()}
	srv := httptest.NewServer(s3)
	t.Cleanup(srv.Close)
	db := openTestDB(t)
	dataDir := t.TempDir()
	token, _, err := EnsureSetupToken(context.Background(), db, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	rt := NewRouter(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})), testBrand(), db, WithDataDir(dataDir))
	rt.restorePreflightHTTP = srv.Client()
	body := map[string]any{"setup_token": token, "endpoint": srv.URL, "bucket": "backups", "access_key_id": "AKIDEXAMPLE", "secret_access_key": preflightSecret, "identity": id.String()}
	t.Cleanup(func() {
		for _, m := range s3.methods {
			if m != http.MethodGet {
				t.Errorf("bucket received %s, preflight must only read", m)
			}
		}
		for _, secret := range []string{preflightSecret, id.String(), token} {
			if strings.Contains(logs.String(), secret) {
				t.Error("a secret reached the logs")
			}
		}
	})
	return rt, db, s3, body
}

func postPreflight(t *testing.T, rt *Router, body map[string]any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/setup/restore-preflight", bytes.NewReader(raw)))
	out := rec.Body.String()
	if strings.Contains(out, preflightSecret) || strings.Contains(out, "AGE-SECRET-KEY-1") {
		t.Errorf("response echoes a secret: %s", out)
	}
	return rec.Code, out
}

func TestRestorePreflight_ListsAndOpensNewest(t *testing.T) {
	rt, _, _, body := preflightFixture(t)
	code, out := postPreflight(t, rt, body)
	if code != http.StatusOK || !strings.Contains(out, `"key_check":"opens"`) || !strings.Contains(out, `"schema":"compatible"`) || !strings.Contains(out, " restore --from ") {
		t.Fatalf("got %d %s", code, out)
	}
	other, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	body["identity"] = other.String()
	if _, out := postPreflight(t, rt, body); !strings.Contains(out, `"key_check":"wrong_key"`) {
		t.Errorf("wrong identity: %s", out)
	}
	body["identity"] = "AGE-SECRET-KEY-1NOTAKEY"
	if code, _ := postPreflight(t, rt, body); code != http.StatusBadRequest {
		t.Errorf("malformed identity = %d", code)
	}
}

func TestRestorePreflight_StoreErrorStaysGeneric(t *testing.T) {
	rt, _, s3, body := preflightFixture(t)
	s3.deny = true
	if code, out := postPreflight(t, rt, body); code != http.StatusBadGateway || !strings.Contains(out, "refused the credentials") {
		t.Fatalf("got %d %s", code, out)
	}
}

func TestRestorePreflight_TokenRequiredAndRateLimited(t *testing.T) {
	rt, _, s3, body := preflightFixture(t)
	limited := false
	for i := 0; i < 30 && !limited; i++ {
		body["setup_token"] = []string{"", "wrong"}[i%2]
		code, _ := postPreflight(t, rt, body)
		limited = code == http.StatusTooManyRequests
		if !limited && code != http.StatusForbidden {
			t.Fatalf("bad token = %d", code)
		}
	}
	if !limited || len(s3.methods) != 0 {
		t.Errorf("limited = %v, bucket calls = %d", limited, len(s3.methods))
	}
}

func TestRestorePreflight_RefusedOnceAdminExists(t *testing.T) {
	rt, db, s3, body := preflightFixture(t)
	bootstrapTestAdmin(t, db)
	if code, _ := postPreflight(t, rt, body); code != http.StatusForbidden || len(s3.methods) != 0 {
		t.Fatalf("code = %d, bucket calls = %d", code, len(s3.methods))
	}
}

func TestRestorePreflight_RefusesInternalEndpoints(t *testing.T) {
	rt, _, _, body := preflightFixture(t)
	rt.restorePreflightHTTP = nil
	for _, ep := range []string{"http://169.254.169.254", "http://127.0.0.1:9", "http://[fd00:ec2::254]"} {
		body["endpoint"] = ep
		if code, out := postPreflight(t, rt, body); code != http.StatusBadGateway || !strings.Contains(out, "is refused") {
			t.Errorf("%s: got %d %s", ep, code, out)
		}
	}
}
