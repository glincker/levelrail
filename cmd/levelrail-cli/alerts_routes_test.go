package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAlertsRoutesListEmptyShowsNextCommand(t *testing.T) {
	srv, _ := newRecordingServer(t, `[]`)
	args := []string{"alerts", "routes", "list", "--api-url", srv.URL, "--token", "t"}
	var out, errb bytes.Buffer
	if code := run("levelrail-cli-test", args, &out, &errb, envMap()); code != exitOK || !strings.Contains(out.String(), "levelrail-cli-test alerts routes create --name") {
		t.Fatalf("exit %d out %q err %q", code, out.String(), errb.String())
	}
	out.Reset()
	if code := run("levelrail-cli-test", append(args, "--json"), &out, &errb, envMap()); code != exitOK || strings.TrimSpace(out.String()) != "[]" {
		t.Fatalf("json: exit %d out %q", code, out.String())
	}
}

func TestAlertsRoutesUpdateChangesOnlyPassedFlags(t *testing.T) {
	route := `{"id":"r1","name":"ops","position":5,"enabled":true,"channel_id":"c1","app":"web"}`
	var put string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			put = string(b)
			_, _ = w.Write(b)
			return
		}
		_, _ = w.Write([]byte("[" + route + "]"))
	}))
	t.Cleanup(srv.Close)
	out, _ := runCLIExpectOK(t, []string{"alerts", "routes", "update", "r1", "--severity", "critical", "--json", "--api-url", srv.URL})
	for _, want := range []string{`"severity":"critical"`, `"position":5`, `"channel_id":"c1"`, `"app":"web"`, `"enabled":true`} {
		if !strings.Contains(put, want) {
			t.Errorf("PUT body %s lacks %s", put, want)
		}
	}
	if !strings.Contains(out, "alerts routes preview --app web") {
		t.Errorf("no next step in %q", out)
	}
	if _, code := runCLICode([]string{"alerts", "routes", "update", "r1", "--api-url", srv.URL}); code != exitValidation {
		t.Errorf("no flags: exit %d", code)
	}
}
