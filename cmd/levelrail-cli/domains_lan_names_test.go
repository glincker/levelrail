package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDomainsLANNamesPick(t *testing.T) {
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet {
			writes = append(writes, r.Method+" "+r.URL.Path+" "+string(bytes.TrimSpace(body)))
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/apps/taken/") {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"domain is taken"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(apiclient.LANNamesStatus{
			Enabled:    true,
			Names:      []apiclient.LANName{{LANNameHeld: apiclient.LANNameHeld{Name: "nas.local", App: "files"}, State: "pending", URL: "https://nas.local"}},
			Candidates: []apiclient.LANNameHeld{{Name: "photos.local", App: "photos"}, {Name: "taken.local", App: "taken"}},
			Guarded:    []apiclient.LANNameHeld{{Name: "vault.local", App: "vault"}},
		})
	}))
	defer srv.Close()
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		writes = nil
		code := runDomainsLANNames("cli", append(args, "--api-url", srv.URL), &out, &errOut, func(string) (string, bool) { return "", false })
		return code, out.String() + errOut.String()
	}
	approve := func(held string) string {
		return `POST /api/v1/settings/lan-names/approve {"names":[` + held + `]}`
	}
	add := func(app string) string {
		return `PATCH /api/v1/apps/` + app + `/domains {"add":["` + app + `.local"],"dns":"off"}`
	}
	photos := approve(`{"name":"photos.local","app":"photos"}`)
	for _, tc := range []struct {
		args []string
		ok   bool
		want []string
	}{
		{[]string{"add", "photos"}, true, []string{add("photos"), photos}},
		{[]string{"add", "--all"}, false, []string{add("photos"), add("taken"), photos}},
		{[]string{"add", "missing"}, false, nil},
		{[]string{"add", "vault"}, false, nil},
		{[]string{"add"}, false, nil},
		{[]string{"approve", "nas.local"}, true, []string{approve(`{"name":"nas.local","app":"files"}`)}},
		{[]string{"new-apps", "maybe"}, false, nil},
		{[]string{"off"}, true, []string{`PATCH /api/v1/settings/lan-names {"enabled":false}`}},
	} {
		code, out := run(tc.args...)
		if (code == exitOK) != tc.ok || !slices.Equal(writes, tc.want) {
			t.Errorf("%v: exit %d, writes %q, output %s", tc.args, code, writes, out)
		}
	}
	if code, out := run("status"); code != exitOK || !strings.Contains(out, "approve nas.local") || !strings.Contains(out, "add photos.local") || !strings.Contains(out, "app vault, another domain of it has a sign-in") {
		t.Errorf("status: %d %s", code, out)
	}
}
