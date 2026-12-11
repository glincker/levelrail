package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/store"
)

func attachedChatFixture(t *testing.T) (*store.DB, *Router, *http.Cookie) {
	t.Helper()
	db := openTestDB(t)
	setter := &fakeSecretSetter{resolveValues: map[string]string{"web/MODEL_API_KEY": "model-value"}}
	svc := models.NewService(db, nil, models.NewHostResolver("", nil), "")
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithModels(svc), WithSecretSetter(setter))
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:v1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/models", `{"name":"chat","engine":"ollama","model":"llama3.1:8b","domain":"chat.example.com"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create model = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/models", `{"model":"chat"}`); rec.Code != http.StatusCreated {
		t.Fatalf("attach = %d %s", rec.Code, rec.Body.String())
	}
	return db, rt, cookie
}

func TestAppModels_KeyNotRevealable(t *testing.T) {
	db, rt, cookie := attachedChatFixture(t)
	// A declaration saved before this guard existed must not open the key up.
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:v1", Port: 80, SecretEnv: []store.SecretEnvRef{{Name: "MODEL_API_KEY"}}}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/apps/web/secrets/MODEL_API_KEY/reveal", "/api/v1/apps/web/env/export"} {
		if rec := doModels(t, rt, cookie, http.MethodPost, path, `{}`); strings.Contains(rec.Body.String(), "model-value") {
			t.Errorf("%s = %d, carries the key", path, rec.Code)
		}
	}
}

func TestAppModels_OwnedNamesRefused(t *testing.T) {
	db, rt, cookie := attachedChatFixture(t)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/apps/web/secrets/MODEL_API_KEY", `{"value":"x"}`},
		{http.MethodDelete, "/api/v1/apps/web/secrets/MODEL_API_KEY", ""},
		{http.MethodPut, "/api/v1/apps/web/env", `{"set":{"MODEL_BASE_URL":"x"}}`},
		{http.MethodPost, "/api/v1/apps/web/connections", `{"database":"pg","env_var":"MODEL_NAME"}`},
		{http.MethodPut, "/api/v1/apps/web/database", `{"database_name":"pg","env_var":"MODEL_API_KEY"}`},
	} {
		if rec := doModels(t, rt, cookie, c.method, c.path, c.body); rec.Code != http.StatusConflict {
			t.Errorf("%s %s = %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}

func TestAppModels_ModelDeleteRemovesSecretAndBlocksAttach(t *testing.T) {
	db, _, _ := attachedChatFixture(t)
	ctx := context.Background()
	if err := db.SaveServiceDEK(ctx, "web", []byte("dek")); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSecretValue(ctx, "web", "MODEL_API_KEY", []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "img:v1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkModelDeleting(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	late := store.AppModelAttachment{AppName: "other", ModelName: "chat", EnvPrefix: "MODEL", KeyID: "k"}
	if err := db.AddAppModelAttachment(ctx, late); !errors.Is(err, store.ErrModelNotFound) {
		t.Errorf("attach during delete = %v", err)
	}
	if err := db.DeleteModel(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	if has, err := db.HasSecretValue(ctx, "web", "MODEL_API_KEY"); err != nil || has {
		t.Errorf("secret left behind: %v %v", has, err)
	}
	if err := db.AddAppModelAttachment(ctx, late); !errors.Is(err, store.ErrModelNotFound) {
		t.Errorf("attach after delete = %v", err)
	}
}

func TestAppModels_AppDeleteStopsOnRevokeError(t *testing.T) {
	db, rt, cookie := attachedChatFixture(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER block_revoke BEFORE UPDATE ON model_keys BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if rec := doModels(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web", ""); rec.Code < http.StatusBadRequest {
		t.Errorf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Errorf("app gone after failed revoke: %v", err)
	}
}
