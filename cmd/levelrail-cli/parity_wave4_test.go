package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRun_ParityWave4Verbs(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantBody   string
	}{
		{"local mode reset", []string{"system", "local-mode-reset", "--yes"}, http.MethodPost, "/api/v1/local-mode/reset", ""},
		{"banner remove", []string{"orgs", "banner-image-remove", "o1", "--yes"}, http.MethodDelete, "/api/v1/organizations/o1/banner-image", ""},
		{"saml test result", []string{"sso", "saml-test-result", "c1"}, http.MethodGet, "/api/v1/sso/saml/connections/c1/test/result", ""},
		{"progress set", []string{"onboarding", "progress-set", "--set", "step=3"}, http.MethodPut, "/api/v1/onboarding/progress", `"step":3`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotPath, gotBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				buf := new(bytes.Buffer)
				_, _ = buf.ReadFrom(r.Body)
				gotMethod, gotPath, gotBody = r.Method, r.URL.Path, buf.String()
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			args := append(append([]string{}, tc.args...), "--api-url", srv.URL, "--token", "tok")
			var stdout, stderr bytes.Buffer
			if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if gotMethod != tc.wantMethod || gotPath != tc.wantPath {
				t.Fatalf("got %s %s, want %s %s", gotMethod, gotPath, tc.wantMethod, tc.wantPath)
			}
			if tc.wantBody != "" && !bytes.Contains([]byte(gotBody), []byte(tc.wantBody)) {
				t.Fatalf("body %q lacks %q", gotBody, tc.wantBody)
			}
		})
	}
}
