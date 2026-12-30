package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrintLinkNextSuggestsDatabaseURL(t *testing.T) {
	for _, tc := range []struct {
		name, engine, app string
		want              bool
	}{
		{"sql and unset", "postgres", `{"name":"web"}`, true},
		{"already set", "postgres", `{"name":"web","env":{"DATABASE_URL":"x"}}`, false},
		{"secret set", "mysql", `{"name":"web","secret_env":["DATABASE_URL"]}`, false},
		{"not sql", "redis", `{"name":"web"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/databases/pg":
					_, _ = io.WriteString(w, `{"name":"pg","engine":"`+tc.engine+`"}`)
				case "/api/v1/apps":
					_, _ = io.WriteString(w, `[{"name":"web"}]`)
				case "/api/v1/apps/web":
					_, _ = io.WriteString(w, tc.app)
				case "/api/v1/apps/web/connections":
					_, _ = io.WriteString(w, `[]`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			var out bytes.Buffer
			client := apiClientFromFlags("levelrail-cli", srv.URL, "t", "", func(string) (string, bool) { return "", false })
			printLinkNext(context.Background(), client, "levelrail-cli", "pg", &out)
			if got := strings.Contains(out.String(), "--env-var DATABASE_URL"); got != tc.want {
				t.Errorf("output %q, want suggestion %v", out.String(), tc.want)
			}
		})
	}
}
