package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecoverInterrupted(t *testing.T) {
	t.Parallel()
	const item = `{"id":"rst_1","kind":"volume_restore","app":"shop","summary":"A restart cut off the restore","copy_volume":"copy-1","plan_hash":"h1","actions":[{"action":"put_back","text":"Put the previous files back"},{"action":"start","text":"Start shop","risk":"half filled"}]}`
	posted, items := "", item
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			posted = string(b)
			_, _ = w.Write([]byte(`{"run":{"id":"r1","state":"done","message":"put back"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"app":"shop","items":[` + items + `]}`))
	}))
	defer srv.Close()
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		full := append([]string{"interrupted"}, args...)
		if code := runRecover("cli", append(full, "--api-url", srv.URL, "--token", "t"), &out, &errOut, func(string) (string, bool) { return "", false }); code != want {
			t.Fatalf("%v: exit %d, want %d: %s", args, code, want, errOut.String())
		}
		return out.String()
	}
	if out := run(exitOK, "list"); !strings.Contains(out, "shop") {
		t.Errorf("list: %s", out)
	}
	if out := run(exitOK, "list", "shop"); !strings.Contains(out, "recover interrupted put-back shop") || !strings.Contains(out, "half filled") {
		t.Errorf("list of one app: %s", out)
	}
	if out := run(exitOK, "put-back", "shop"); posted != "" || !strings.Contains(out, "copy-1") || !strings.Contains(out, "nothing changed") {
		t.Fatalf("the plan wrote or showed too little: %q %s", posted, out)
	}
	if out := run(exitOK, "start", "shop"); posted != "" || !strings.Contains(out, "RISK") {
		t.Fatalf("the risk is not shown: %q %s", posted, out)
	}
	run(exitValidation, "finish", "shop", "--yes")
	run(exitValidation, "finish", "shop", "--leave-stopped", "--yes")
	items = item + "," + strings.Replace(item, "rst_1", "rst_2", 1)
	run(exitValidation, "put-back", "shop", "--yes")
	if posted != "" {
		t.Fatalf("a refused call posted %s", posted)
	}
	if run(exitOK, "put-back", "shop", "--id", "rst_2", "--yes"); !strings.Contains(posted, `"id":"rst_2"`) || !strings.Contains(posted, `"plan_hash":"h1"`) || !strings.Contains(posted, `"action":"put_back"`) {
		t.Errorf("posted %s", posted)
	}
}
