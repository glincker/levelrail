package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginOptionsInstallKind(t *testing.T) {
	inContainer, readFile := installKindInContainer, installKindReadFile
	t.Cleanup(func() { installKindInContainer, installKindReadFile = inContainer, readFile })

	cases := []struct {
		name      string
		container bool
		vendor    string
		want      string
	}{
		{"host", false, "Synology Inc.", installKindHost},
		{"container", true, "", installKindContainer},
		{"synology", true, "Synology Inc.", installKindSynology},
	}
	rt, _ := newTestRouter(t)
	for _, c := range cases {
		installKindInContainer = func() bool { return c.container }
		installKindReadFile = func(string) ([]byte, error) {
			if c.vendor == "" {
				return nil, fs.ErrNotExist
			}
			return []byte(c.vendor), nil
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/login-options", nil))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out["install_kind"] != c.want {
			t.Fatalf("%s: install_kind = %v, want %q", c.name, out["install_kind"], c.want)
		}
		if strings.Contains(rec.Body.String(), "Synology Inc.") || strings.Contains(rec.Body.String(), "setup-token") {
			t.Fatalf("%s: response leaks host detail: %s", c.name, rec.Body.String())
		}
	}
}
