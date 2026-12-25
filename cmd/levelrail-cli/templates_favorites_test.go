package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestTemplatesStarKeepsRecentAndLists(t *testing.T) {
	doc := apiclient.TemplateFavorites{Favorites: []string{"gone"}, Recent: []string{"redis"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/me/preferences/template-favorites":
			if r.Method == http.MethodPut {
				doc = apiclient.TemplateFavorites{}
				if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
					t.Error(err)
				}
			}
			_ = json.NewEncoder(w).Encode(doc)
		case "/api/v1/service-templates":
			_, _ = w.Write([]byte(`[{"id":"ghost","name":"Ghost","category":"CMS"},{"id":"redis","name":"Redis","category":"Cache"}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	cli := func(args ...string) (int, string) {
		var stdout, stderr bytes.Buffer
		code := run("levelrail-cli-test", append(append([]string{"templates"}, args...), "--api-url", srv.URL), &stdout, &stderr, envMap())
		return code, stdout.String() + stderr.String()
	}

	if code, out := cli("star", "ghost"); code != exitOK || !strings.Contains(out, "starred ghost") {
		t.Fatalf("star: code=%d out=%q", code, out)
	}
	if strings.Join(doc.Favorites, ",") != "gone,ghost" || strings.Join(doc.Recent, ",") != "redis" {
		t.Fatalf("saved doc = %+v", doc)
	}
	if code, out := cli("star", "nope"); code != exitValidation || len(doc.Favorites) != 2 {
		t.Fatalf("unknown id: code=%d out=%q doc=%+v", code, out, doc)
	}
	if code, out := cli("starred"); code != exitOK || !strings.Contains(out, "Ghost") || !strings.Contains(out, "no longer in the catalog") {
		t.Fatalf("starred: code=%d out=%q", code, out)
	}
	if code, out := cli("unstar", "gone"); code != exitOK || strings.Join(doc.Favorites, ",") != "ghost" {
		t.Fatalf("unstar: code=%d out=%q doc=%+v", code, out, doc)
	}
	if code, out := cli("recent"); code != exitOK || !strings.Contains(out, "Redis") || strings.Contains(out, "Ghost") {
		t.Fatalf("recent: code=%d out=%q", code, out)
	}
}
