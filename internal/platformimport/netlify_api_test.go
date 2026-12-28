package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNetlifyDiscover(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sites":
			_, _ = w.Write([]byte(`[{"id":"s1","name":"docs","account_id":"a","custom_domain":"docs.example.com",
			"build_settings":{"repo_url":"https://github.com/acme/docs","repo_branch":"main","cmd":"npm run build","dir":"dist"}}]`))
		case "/accounts/a/env":
			_, _ = w.Write([]byte(`[{"key":"MODE","values":[{"value":"prod","context":"production"}]},{"key":"KEY","is_secret":true,"values":[{"value":"x"}]}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	src, err := NewNetlify(srv.URL, "tok", ClientOptions{Policy: NetworkPolicy{AllowLoopback: true}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := d.Apps[0]
	if a.Build.PublishDir != "dist" || a.Domains[0] != "docs.example.com" || len(a.Env) != 2 || a.Env[0].Value != "" || a.Env[1].Value != "prod" {
		t.Fatalf("app = %+v", a)
	}
}
