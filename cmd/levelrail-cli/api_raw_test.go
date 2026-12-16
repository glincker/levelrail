package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/iac"
)

func TestAPIRawCommand(t *testing.T) {
	var elsewhere int
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	defer other.Close()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/away" {
			http.Redirect(w, r, other.URL, http.StatusFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		_, _ = w.Write([]byte(`{"name":"web"}`))
	}))
	defer srv.Close()
	call := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := run("levelrail-cli-test", append([]string{"api", "--api-url", srv.URL, "--token", "tok-secret"}, args...), &out, &errOut, envMap())
		if strings.Contains(out.String()+errOut.String(), "tok-secret") {
			t.Errorf("token printed for %v", args)
		}
		return code, out.String()
	}
	if code, out := call("/api/v1/apps", "--query", "name"); code != exitOK || !strings.Contains(out, "web") {
		t.Fatalf("get: %d %q", code, out)
	}
	call("api/v1/apps", "-X", "GET", "-f", "limit=1")
	call("/api/v1/apps", "-f", "name=web")
	want := []string{"GET /api/v1/apps ", "GET /api/v1/apps?limit=1 ", `POST /api/v1/apps {"name":"web"}`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("requests = %q", got)
	}
	for _, target := range []string{other.URL + "/x", "//example.com/x", "/api/v1/away"} {
		if code, _ := call(target); code == exitOK {
			t.Errorf("%s was allowed", target)
		}
	}
	if elsewhere != 0 {
		t.Errorf("another host was reached %d times", elsewhere)
	}
}

func TestAPIRawPlanSummaryMarkdown(t *testing.T) {
	var out bytes.Buffer
	printPlanSummary(&out, iac.Plan{
		Summary: iac.Summary{Update: 1},
		Changes: []iac.Change{{Action: iac.ActionUpdate, Fields: []iac.FieldChange{{Path: "env.A", Op: iac.OpAdd, New: "```@x"}}}},
	})
	s := out.String()
	if !strings.Contains(s, "| 0 | 1 | 0 | 0 | 0 |") || !strings.Contains(s, "````\n") || strings.Contains(s, "Plan: ") {
		t.Errorf("summary = %q", s)
	}
}
