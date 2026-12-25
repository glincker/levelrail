package githubapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_ExistingApp(t *testing.T) {
	var patched map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /app":
			_, _ = w.Write([]byte(`{"id":7,"name":"demo","owner":{"login":"acme","type":"Organization"},"permissions":{"contents":"read"}}`))
		case "GET /app/installations":
			_, _ = w.Write([]byte(`[{"id":1,"app_id":7,"account":{"login":"acme","type":"Organization"}}]`))
		case "PATCH /app/hook/config":
			_ = json.NewDecoder(r.Body).Decode(&patched)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	ctx := context.Background()

	app, err := c.GetApp(ctx, "", "jwt")
	if err != nil || app.OwnerLogin != "acme" || app.OwnerType != "organization" || app.Permissions["contents"] != "read" {
		t.Fatalf("GetApp() = %+v, %v", app, err)
	}
	ins, truncated, err := c.ListAppInstallations(ctx, "", "jwt")
	if err != nil || truncated || len(ins) != 1 || ins[0].AccountLogin != "acme" {
		t.Fatalf("ListAppInstallations() = %+v, %v, %v", ins, truncated, err)
	}
	if err := c.UpdateHookConfig(ctx, "", "jwt", "https://cp.example.com/hook", "s"); err != nil {
		t.Fatalf("UpdateHookConfig() error = %v", err)
	}
	if patched["url"] != "https://cp.example.com/hook" || patched["secret"] != "s" || patched["content_type"] != "json" {
		t.Errorf("patched = %v", patched)
	}
}
