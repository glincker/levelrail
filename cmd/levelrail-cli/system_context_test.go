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

func TestRun_SystemContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.ServerContext{
			Apps:        []apiclient.ServerContextApp{{Name: "web", Project: "shop"}},
			Omitted:     map[string]int{"apps": 3},
			Unavailable: []string{"servers"},
		})
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	if got := run("levelrail-cli-test", []string{"system", "context", "--api-url", srv.URL}, &out, &errOut, envMap()); got != exitOK {
		t.Fatalf("exit %d %q", got, errOut.String())
	}
	for _, want := range []string{"web  shop", "apps: 3", "unavailable:\n  servers"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %q", want, out.String())
		}
	}
}
