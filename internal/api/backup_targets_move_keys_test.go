package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// rowWatchingSecrets records the endpoint stored at the moment each key value is written.
type rowWatchingSecrets struct {
	db   *store.DB
	id   string
	seen []string
}

func (s *rowWatchingSecrets) SetValue(ctx context.Context, _, envKey, plaintext string) error {
	if envKey == "secret_access_key" && plaintext != "" {
		t, err := s.db.GetBackupTarget(ctx, s.id)
		if err != nil {
			return err
		}
		s.seen = append(s.seen, t.Endpoint)
	}
	return nil
}

func TestUpdateBackupTargetMoveWritesKeyAfterRow(t *testing.T) {
	secrets := &rowWatchingSecrets{}
	rt, db := newTestRouterWithBackupSecrets(t, secrets)
	cookie := loginTestSession(t, rt, db)
	target := seedBackupTargetForAPI(t, db)
	secrets.db, secrets.id = db, target.ID

	const endpoint = "https://moved.example.com"
	body := `{"name":"moved","provider":"custom","endpoint":"` + endpoint + `","region":"auto","bucket":"b","access_key_id":"k","secret_access_key":"v"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/backup-targets/"+target.ID, body))
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	if len(secrets.seen) != 1 || secrets.seen[0] != endpoint {
		t.Fatalf("new key was written while the row held %v", secrets.seen)
	}
}
