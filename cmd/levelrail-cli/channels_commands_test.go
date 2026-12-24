package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestChannelsCommands_WritesOnlyTheShownPlan(t *testing.T) {
	stored, writes := `["chn_a/C1/shop"]`, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			writes = append(writes, string(b))
		}
		_, _ = io.WriteString(w, `{"key":"chat.command_apps","kind":"string_list","value":`+stored+`}`)
	}))
	defer srv.Close()
	run := func(extra ...string) (int, string) {
		var out, errOut bytes.Buffer
		args := append([]string{"chn_a", "--conversation", "C1", "--allow", "blog", "--api-url", srv.URL, "--token", "t"}, extra...)
		code := runChannelsCommands("cli", args, &out, &errOut, func(string) (string, bool) { return "", false })
		return code, errOut.String()
	}
	code, plan := run()
	m := regexp.MustCompile(`--confirm (\w+)`).FindStringSubmatch(plan)
	if code != exitValidation || m == nil || !strings.Contains(plan, "now:   shop") || len(writes) != 0 {
		t.Fatalf("plan: code %d writes %v\n%s", code, writes, plan)
	}
	stored = `[]`
	if code, _ = run("--confirm", m[1]); code != exitValidation || len(writes) != 0 {
		t.Fatalf("a changed list must refuse the old plan: code %d writes %v", code, writes)
	}
	stored = `["chn_a/C1/shop"]`
	if code, msg := run("--confirm", m[1]); code != exitOK || len(writes) != 1 || !strings.Contains(writes[0], `"expect_value":["chn_a/C1/shop"]`) {
		t.Fatalf("apply: code %d writes %v\n%s", code, writes, msg)
	}
}
