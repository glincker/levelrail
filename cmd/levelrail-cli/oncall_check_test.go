package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnCallCheckAndCover(t *testing.T) {
	writes := 0
	const report = `{"schedule_id":"oc_1","schedule":"Payments","verdict":"nobody","until":"2026-02-01T00:00:00Z","spans":[{"from":"2026-01-05T09:00:00Z","until":"2026-01-12T09:00:00Z","user_id":"user_gone","verdict":"nobody","issues":[{"code":"person_removed","step":1,"user_id":"user_gone"}]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost:
			writes++
			_, _ = w.Write([]byte(`{"id":"ov_1","user_id":"ann","starts_at":"2026-01-05T09:00:00Z","ends_at":"2026-01-12T09:00:00Z"}`))
		case r.URL.Path == "/api/v1/oncall/check":
			_, _ = w.Write([]byte("[" + report + "]"))
		case strings.HasSuffix(r.URL.Path, "/check"):
			_, _ = w.Write([]byte(report))
		case r.URL.Path == "/api/v1/users":
			_, _ = w.Write([]byte(`[]`))
		default:
			_, _ = w.Write([]byte(`[{"id":"oc_1","name":"Payments","default_channel_id":"ch","members":[{"user_id":"ann"}],"overrides":[]}]`))
		}
	}))
	defer srv.Close()

	call := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", append(args, "--api-url", srv.URL), &out, &errb, envMap())
		return code, out.String() + errb.String()
	}
	if code, out := call("oncall", "check"); code != exitCheckFailed || !strings.Contains(out, "user_gone is not found") {
		t.Errorf("check: exit %d, %s", code, out)
	}
	if code, out := call("oncall", "cover", "Payments", "--user", "nobody-here", "--yes"); code != exitValidation || writes != 0 {
		t.Errorf("unknown person: exit %d writes %d, %s", code, writes, out)
	}
	if code, out := call("oncall", "cover", "Payments", "--user", "ann", "--dry-run"); code != exitOK || writes != 0 {
		t.Errorf("dry run: exit %d writes %d, %s", code, writes, out)
	}
	if code, out := call("oncall", "cover", "Payments", "--user", "ann"); code != exitUsage || writes != 0 {
		t.Errorf("without --yes: exit %d writes %d, %s", code, writes, out)
	}
	if _, out := call("oncall", "cover", "Payments", "--user", "ann", "--yes"); writes != 1 || !strings.Contains(out, "override ov_1 added") {
		t.Errorf("apply: writes %d, %s", writes, out)
	}
}
