package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetExternalAppKeepsImageUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"name":"blog","containers":[{"name":"web","update":{"available":true,"checked_at":"t"}},{"name":"db","update":{"available":null,"checked_at":"t"}}]}`))
	}))
	defer srv.Close()
	app, err := NewClient(srv.URL, "tok").GetExternalApp(context.Background(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(app)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"available":true`, `"available":null`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("json %s missing %s", out, want)
		}
	}
}
