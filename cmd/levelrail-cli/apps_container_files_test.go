package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestContainerFilesWriteVerbs(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.RequestURI() + " " + string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	src := filepath.Join(t.TempDir(), "in.txt")
	if err := os.WriteFile(src, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/apps/web/container-files"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"put", "web", "/app/in.txt", "--from", src}, "PUT " + base + "?path=%2Fapp%2Fin.txt hello"},
		{[]string{"mkdir", "web", "/app/d"}, "POST " + base + "/mkdir?path=%2Fapp%2Fd "},
		{[]string{"rm", "web", "/app/d", "--recursive", "--yes"}, "DELETE " + base + "?path=%2Fapp%2Fd&recursive=true "},
	} {
		got = ""
		args := append(append([]string{"apps", "container-files"}, tc.args...), "--api-url", srv.URL, "--token", "t")
		if code, _, errOut := runCLI(args...); code != exitOK || got != tc.want {
			t.Errorf("%s: code %d request %q want %q err %q", tc.args[0], code, got, tc.want, errOut)
		}
	}
}
