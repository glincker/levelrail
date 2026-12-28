package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/store"
)

const composeWithModel = `services:
  web:
    image: nginx:1.27
    models:
      - llm
models:
  llm:
    model: llama3.1:8b
`

func TestComposeModelsUnknownGivesNoticeAndDeploys(t *testing.T) {
	db := openTestDB(t)
	svc := models.NewService(db, nil, models.NewHostResolver("", nil), "")
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithModels(svc), WithSecretSetter(&fakeSecretSetter{}))
	cookie := loginTestSession(t, rt, db)
	rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/apps/myapp/compose", composeWithModel)
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "is not on this server") || strings.Contains(body, "is not supported and was ignored") {
		t.Fatalf("notices = %s", body)
	}
}

func TestComposeModelsAttachesKnownModel(t *testing.T) {
	db := openTestDB(t)
	setter := &fakeSecretSetter{}
	svc := models.NewService(db, nil, models.NewHostResolver("", nil), "")
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithModels(svc), WithSecretSetter(setter))
	cookie := loginTestSession(t, rt, db)
	if rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/models", `{"name":"chat","engine":"ollama","model":"llama3.1:8b","domain":"chat.example.com"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create model = %d %s", rec.Code, rec.Body.String())
	}
	rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/apps/myapp/compose", composeWithModel)
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
	}
	list, err := db.ListAppModelAttachments(t.Context(), "myapp-web")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].EnvPrefix != "LLM" || setter.lastKey != "LLM_API_KEY" {
		t.Fatalf("attachments = %+v, secret %q", list, setter.lastKey)
	}
	if strings.Contains(rec.Body.String(), setter.lastValue) {
		t.Fatal("deploy response carries the key")
	}
}

func TestComposeModelsPreview(t *testing.T) {
	db := openTestDB(t)
	setter := &fakeSecretSetter{}
	svc := models.NewService(db, nil, models.NewHostResolver("", nil), "")
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithModels(svc), WithSecretSetter(setter))
	cookie := loginTestSession(t, rt, db)
	preview := func(body string) string {
		t.Helper()
		rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/compose/preview", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "is not supported and was ignored") {
			t.Fatalf("models reported as ignored: %s", rec.Body.String())
		}
		return rec.Body.String()
	}
	if body := preview(composeWithModel); !strings.Contains(body, "is not on this server") {
		t.Fatalf("unknown model notices = %s", body)
	}
	if rec := doModels(t, rt, cookie, http.MethodPost, "/api/v1/models", `{"name":"chat","engine":"ollama","model":"llama3.1:8b","domain":"chat.example.com"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create model = %d %s", rec.Code, rec.Body.String())
	}
	if body := preview(composeWithModel + "    context_size: 4096\n"); !strings.Contains(body, "will be attached as LLM_BASE_URL") || !strings.Contains(body, "context_size not applied") {
		t.Fatalf("plan notices = %s", body)
	}
	undeclared := "services:\n  web:\n    image: nginx:1.27\n    models: [chat]\n"
	if body := preview(undeclared); !strings.Contains(body, "is not declared") {
		t.Fatalf("undeclared notices = %s", body)
	}
	if setter.lastKey != "" {
		t.Fatalf("preview wrote secret %q", setter.lastKey)
	}
}

func TestComposeModelsDeployMatchesOnlyReadableModels(t *testing.T) {
	db := openTestDB(t)
	svc := models.NewService(db, nil, models.NewHostResolver("", nil), "")
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithModels(svc), WithSecretSetter(&fakeSecretSetter{}))
	admin := loginTestSession(t, rt, db)
	if rec := doModels(t, rt, admin, http.MethodPost, "/api/v1/models", `{"name":"private-chat","engine":"ollama","model":"llama3.1:8b","domain":"chat.example.com"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create model = %d %s", rec.Code, rec.Body.String())
	}
	user := storeUserWithAbilitiesForTest(t, db, "scoped@example.com", []string{AbilityRoot})
	attachTestPolicy(t, db, "deny-chat", "Deny", AbilityRead, "model:private-chat", store.PrincipalTypeUser, user.ID)

	rec := doModels(t, rt, sessionCookieForTest(t, rt, user.ID), http.MethodPost, "/api/v1/apps/myapp/compose", composeWithModel)
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); strings.Contains(body, "private-chat") || !strings.Contains(body, "is not on this server") {
		t.Errorf("notices = %s, want the model reported as absent", body)
	}
	if list, err := db.ListAppModelAttachments(t.Context(), "myapp-web"); err != nil || len(list) != 0 {
		t.Errorf("attachments = %+v, %v, want none", list, err)
	}

	// Without a caller the deploy still sees every model and attaches none.
	r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/myapp/compose", nil)
	file := &compose.File{ModelUses: []compose.ModelUse{{Service: "web", Key: "llm", Ref: "llama3.1:8b"}}}
	notices := rt.attachComposeModels(r, "myapp", file, []store.DesiredService{{Name: "myapp-web"}}, composeDeployOpts{noCaller: true})
	if len(notices) != 1 || !strings.Contains(notices[0].Message, "no signed-in user") {
		t.Errorf("push deploy notices = %+v", notices)
	}
}
