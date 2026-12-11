package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppModels_AttachListDetach(t *testing.T) {
	db := openTestDB(t)
	setter := &fakeSecretSetter{}
	svc := models.NewService(db, nil, models.NewHostResolver("", nil), "")
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithModels(svc), WithSecretSetter(setter))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/models", `{"name":"chat","engine":"ollama","model":"llama3.1:8b","domain":"chat.example.com"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create model = %d %s", rec.Code, rec.Body.String())
	}

	rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/models", `{"model":"chat"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("attach = %d %s", rec.Code, rec.Body.String())
	}
	if setter.lastKey != "MODEL_API_KEY" || setter.lastValue == "" {
		t.Fatalf("secret not stored: %q", setter.lastKey)
	}
	if strings.Contains(rec.Body.String(), setter.lastValue) {
		t.Fatal("attach response carries the key")
	}
	var got appModelResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ModelRef != "llama3.1:8b" || got.BaseURL != "https://chat.example.com/v1" || len(got.EnvVars) != 3 {
		t.Errorf("attachment = %+v", got)
	}
	if rec = doModels(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/models", `{"model":"chat"}`); rec.Code != http.StatusConflict {
		t.Errorf("second attach = %d", rec.Code)
	}
	if rec = doModels(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/models", ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), setter.lastValue) {
		t.Errorf("list = %d %s", rec.Code, rec.Body.String())
	}

	if rec = doModels(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web/models/chat", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("detach = %d %s", rec.Code, rec.Body.String())
	}
	keys, err := svc.ListKeys(ctx, "chat")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k.ID == got.KeyID && k.RevokedAt == nil {
			t.Errorf("key %s not revoked: %+v", k.ID, k)
		}
	}
	if rec = doModels(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/models", ""); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("list after detach = %s", rec.Body.String())
	}
}

func TestAppModels_TeamCallerCannotAttachInstanceModel(t *testing.T) {
	f := newTeamFixture(t)
	for _, role := range []string{store.TeamRoleOwner, store.TeamRoleAdmin} {
		rec := doModels(t, f.rt, f.cookies[role], http.MethodPost, "/api/v1/apps/"+appA+"/models", `{"model":"chat"}`)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "model not found") {
			t.Errorf("%s: attach = %d %s", role, rec.Code, rec.Body.String())
		}
	}
}
