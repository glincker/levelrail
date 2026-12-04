package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStackUnmanagedAndTopologyFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/api/v1/iac/unmanaged":
			_, _ = w.Write([]byte(`{"apps":[{"name":"loose"}],"databases":[]}`))
		case "/api/v1/topology?format=dot":
			_, _ = w.Write([]byte("digraph topology {\n}\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	noEnv := func(string) (string, bool) { return "", false }
	for want, args := range map[string][]string{
		"loose":            {"stack", "unmanaged", "--api-url", srv.URL, "--token", "t"},
		"digraph topology": {"apps", "projects", "topology", "--all", "--format", "dot", "--api-url", srv.URL, "--token", "t"},
	} {
		var out, errOut bytes.Buffer
		var code int
		if args[0] == "stack" {
			code = runStack("cli", args[1:], &out, &errOut, noEnv)
		} else {
			code = runAppsProjectsTopology("cli", args[3:], &out, &errOut, noEnv)
		}
		if code != exitOK || !strings.Contains(out.String(), want) {
			t.Fatalf("%v = %d %q %q", args, code, out.String(), errOut.String())
		}
	}
}
