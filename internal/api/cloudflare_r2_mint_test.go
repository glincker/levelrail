package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/objectstore/objectstoretest"
	"github.com/glincker/levelrail/internal/store"
)

// Joined at runtime so the scanner does not read the fixture as a real credential.
var r2MintTokenValue = "mint-" + "fixture-token-value-77"

func TestCloudflareR2MintedBucketTokenBecomesBackupTarget(t *testing.T) {
	var minted map[string]any
	var created, revoked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		}
		switch {
		case r.Method == http.MethodDelete:
			revoked = append(revoked, r.URL.Path)
			ok(`{}`)
		case r.URL.Path == "/accounts/acc1/tokens/permission_groups":
			ok(`[{"id":"pg_read","name":"Workers R2 Storage Bucket Item Read"},{"id":"pg_write","name":"Workers R2 Storage Bucket Item Write"}]`)
		case r.URL.Path == "/accounts/acc1/tokens" && r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&minted)
			ok(`{"id":"tok_abc","value":"` + r2MintTokenValue + `"}`)
		case r.URL.Path == "/accounts/acc1/r2/buckets" && r.Method == http.MethodGet:
			ok(`{"buckets":[{"name":"gamma","creation_date":"2026-12-03T00:00:00Z"}]}`)
		case r.URL.Path == "/accounts/acc1/r2/buckets" && r.Method == http.MethodPost:
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			created = append(created, body.Name)
			ok(`{"name":"` + body.Name + `","creation_date":"2026-12-15T00:00:00Z"}`)
		default:
			ok(`{}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	secrets := &fakeBackupSecretsSetter{}
	rt, db := newTestRouterWithBackupTargetTest(t, secrets, &fakeBackupTargetTester{})
	rt.cloudflareHub = protectHubFake{}
	cookie := loginTestSession(t, rt, db)
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())

	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/gamma/backup-target", `{"name":"r2-minted"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint target = %d %s", rec.Code, rec.Body)
	}
	secret := sha256.Sum256([]byte(r2MintTokenValue))
	secretHex := hex.EncodeToString(secret[:])
	for _, leak := range []string{r2MintTokenValue, secretHex, "tok_abc"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("response carries key material: %s", rec.Body)
		}
	}
	if !strings.Contains(fmt.Sprint(minted), "com.cloudflare.edge.r2.bucket.acc1_default_gamma") {
		t.Fatalf("token not scoped to the bucket: %v", minted)
	}
	targets, err := db.ListBackupTargets(context.Background())
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets %v %v", targets, err)
	}
	tg := targets[0]
	if tg.Endpoint != "https://acc1.r2.cloudflarestorage.com" || tg.Region != "auto" || tg.Bucket != "gamma" || tg.Provider != store.BackupProviderR2 {
		t.Fatalf("target = %+v", tg)
	}
	var storedID, storedSecret bool
	for _, c := range secrets.calls {
		storedID = storedID || c.plaintext == "tok_abc"
		storedSecret = storedSecret || c.plaintext == secretHex
	}
	if !storedID || !storedSecret {
		t.Fatalf("derived keys not stored through the secret path: %d calls", len(secrets.calls))
	}

	rt.SetStorage(StorageDeps{Options: db, Archive: db})
	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/gamma/storage-destination", `{"name":"r2-dest"}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"preset":"r2"`) || strings.Contains(rec.Body.String(), secretHex) || strings.Contains(rec.Body.String(), r2MintTokenValue) {
		t.Fatalf("storage destination = %d %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/gamma/storage-destination", `{"name":"r2-dry","dry_run":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"credentials":"minted"`) {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}

	// A write through the target's keys lands in the bucket; the S3 stand-in replaces the fixed R2 host.
	s3 := objectstoretest.New("gamma")
	t.Cleanup(s3.Close)
	dest := backup.Destination{Provider: tg.Provider, Endpoint: s3.URL, Region: tg.Region, Bucket: tg.Bucket, AccessKeyID: "tok_abc", SecretAccessKey: secretHex}
	if err := (backup.S3Uploader{}).Upload(context.Background(), dest, "db/dump.sql", strings.NewReader("select 1;"), 9); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if data, found := s3.Data("db/dump.sql"); !found || string(data) != "select 1;" {
		t.Fatalf("object not in bucket: %v %q", found, data)
	}

	// Removing the target revokes the token its keys came from.
	rt.backupSecrets = resolvingBackupSecrets{secrets}
	if rec := doPolicy(t, rt, cookie, http.MethodDelete, "/api/v1/backup-targets/"+tg.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete target = %d %s", rec.Code, rec.Body)
	}
	if len(revoked) != 1 || revoked[0] != "/accounts/acc1/tokens/tok_abc" {
		t.Fatalf("revoked = %v", revoked)
	}

	// A missing bucket is created only when asked.
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/fresh-one/backup-target", `{"name":"r2-fresh"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing bucket without create_bucket = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/r2/buckets/fresh-one/backup-target", `{"name":"r2-fresh","create_bucket":true}`); rec.Code != http.StatusCreated {
		t.Fatalf("create_bucket = %d %s", rec.Code, rec.Body)
	}
	if len(created) != 1 || created[0] != "fresh-one" {
		t.Fatalf("bucket creates = %v", created)
	}
}

type resolvingBackupSecrets struct{ *fakeBackupSecretsSetter }

func (f resolvingBackupSecrets) Resolve(_ context.Context, service, envKey string) (string, error) {
	for i := len(f.calls) - 1; i >= 0; i-- {
		if c := f.calls[i]; c.serviceName == service && c.envKey == envKey {
			return c.plaintext, nil
		}
	}
	return "", errors.New("not found")
}
