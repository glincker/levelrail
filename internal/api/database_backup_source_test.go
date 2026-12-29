package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/store"
)

// A backup id of a database the caller may not read answers like an unknown id on every route that takes one.
func TestBackupSourceHiddenDatabaseIsNotNamed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testBrand(), db,
		WithRestoreRunner(preRestoreRunner{result: make(chan error, 1)}), WithCloneRestoreRunner(newFakeCloneRestoreRunner()),
		WithBackupDownloader(&fakeBackupDownloader{}), WithBackupVerifier(newFakeBackupVerifier()))
	for _, name := range []string{"main", "other"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	seedBackupTargetForAPI(t, db)
	seedSucceededBackupForAPI(t, db, "other")
	for _, id := range []string{"full", "limited"} {
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken("tok-" + id), Abilities: []string{AbilityRoot}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_other", Name: "other", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["database:other"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_other", "pol_other", store.PrincipalTypeToken, "limited"); err != nil {
		t.Fatal(err)
	}

	for _, route := range []struct{ method, path, body string }{
		{http.MethodPost, "/restore", `{"backup_id":"ID"}`},
		{http.MethodPost, "/restore-as-new", `{"backup_id":"ID","new_name":"copy"}`},
		{http.MethodPost, "/branches", `{"backup_id":"ID","name":"copy"}`},
		{http.MethodGet, "/backups/ID/download", ""},
		{http.MethodPost, "/backups/ID/verify", ""},
	} {
		do := func(token, id string) (int, string) {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, bearerRequest(route.method, "/api/v1/databases/main"+strings.ReplaceAll(route.path, "ID", id), strings.ReplaceAll(route.body, "ID", id), token))
			body, _, _ := strings.Cut(rec.Body.String(), `"request_id"`)
			return rec.Code, body
		}
		code, body := do("tok-limited", "bkh_1")
		missingCode, missingBody := do("tok-limited", "bkh_missing")
		if code != http.StatusNotFound || code != missingCode || body != missingBody {
			t.Errorf("%s hidden backup = %d %s, unknown backup = %d %s, want the same 404", route.path, code, body, missingCode, missingBody)
		}
		if code, body := do("tok-full", "bkh_1"); code != http.StatusBadRequest || !strings.Contains(body, "other") {
			t.Errorf("%s readable backup = %d %s, want a 400 naming its database", route.path, code, body)
		}
	}
}

// The client keeps its own copy of the row, so its JSON fields must not drift from the server's.
func TestReverseDNSClientRowMatchesServer(t *testing.T) {
	t.Parallel()
	server, client := reflect.TypeFor[cloudconn.ReverseDNS](), reflect.TypeFor[apiclient.ReverseDNSAddress]()
	if server.NumField() != client.NumField() {
		t.Fatalf("server has %d fields, client has %d", server.NumField(), client.NumField())
	}
	for i := range server.NumField() {
		s, c := server.Field(i), client.Field(i)
		if s.Name != c.Name || s.Type != c.Type || s.Tag != c.Tag {
			t.Errorf("field %d: server %s %s %s, client %s %s %s", i, s.Name, s.Type, s.Tag, c.Name, c.Type, c.Tag)
		}
	}
}
