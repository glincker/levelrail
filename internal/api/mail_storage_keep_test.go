package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/mailstorage"
)

type keepMailSecrets struct{}

func (keepMailSecrets) SetValue(context.Context, string, string, string) error { return nil }
func (keepMailSecrets) Resolve(context.Context, string, string) (string, error) {
	return "not-a-real-value", nil
}
func (keepMailSecrets) DeleteValue(context.Context, string, string) error { return nil }

const keepEndpoint = "http://127.0.0.1:1"

func TestMailStoragePutKeepsAccessKeyID(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	saveMailApp(t, db)
	WithMailBackup(t.TempDir(), nil, nil, keepMailSecrets{})(rt)
	err := rt.mail.backup.saveRecord("mail", mailStorageRecord{Kind: mailStorageBucket, Connection: &mailstorage.Connection{
		ServiceID: "mail", Endpoint: keepEndpoint, Bucket: "b", AccessKeyID: "stored-key-id", PathStyle: true,
	}})
	if err != nil {
		t.Fatal(err)
	}

	body := `{"kind":"s3","endpoint":"` + keepEndpoint + `","bucket":"b","path_style":true,"secret_access_key":"not-a-real-value"}`
	// 422 means the probe ran; without the stored key id this is a 400. The
	// loopback endpoint is refused, so nothing leaves the test.
	rec := mailBackupCall(t, rt, cookie, http.MethodPut, "/api/v1/mail/storage", body)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d %s", rec.Code, rec.Body)
	}
}
