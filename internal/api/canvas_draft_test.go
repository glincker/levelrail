package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestCanvasDraft(t *testing.T) {
	h := newCodeHarness(t, false)
	env := map[string]string{"LEVELRAIL_CANVAS_DRAFT_MAX_BYTES": "1024", "LEVELRAIL_CANVAS_DRAFT_MAX_PROJECTS": "2"}
	h.rt.runtimeSettings = runtimesettings.New(h.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	ctx := context.Background()
	for _, id := range []string{"p1", "p2", "p3"} {
		if err := h.db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
	}
	own := h.userSession()
	other := accountOtherUser(t, h)
	path := func(id string) string { return "/api/v1/projects/" + id + "/canvas-draft" }
	valid := `{"ops":[{"id":"a1","type":"add-app","name":"web","image":"nginx:1.27","port":80},` +
		`{"id":"a2","type":"add-database","name":"db","engine":"postgres","version":"16"},` +
		`{"id":"a3","type":"connect","app":"web","database":"db","envVar":"DATABASE_URL"}],` +
		`"placements":{"app:web":{"x":10,"y":20}}}`
	bigOps := `{"ops":[` + strings.Repeat(`{"id":"r","type":"remove-app","name":"web"},`, 40) + `{"id":"r","type":"remove-app","name":"web"}]}`

	cases := []struct {
		name   string
		method string
		path   string
		body   string
		cookie *http.Cookie
		want   int
		has    string
	}{
		{"empty get", http.MethodGet, path("p1"), "", own, 200, `"ops":[]`},
		{"unknown project", http.MethodGet, path("nope"), "", own, 404, ""},
		{"put", http.MethodPut, path("p1"), valid, own, 200, `"hash":"`},
		{"round trip", http.MethodGet, path("p1"), "", own, 200, `"name":"web"`},
		{"other user sees nothing", http.MethodGet, path("p1"), "", other, 200, `"ops":[]`},
		{"other user cannot write", http.MethodPut, path("p1"), valid, other, 403, ""},
		{"database with blank version", http.MethodPut, path("p1"), `{"ops":[{"id":"d1","type":"add-database","name":"db","engine":"postgres","version":""}]}`, own, 200, `"engine":"postgres"`},
		{"database with bad version", http.MethodPut, path("p1"), `{"ops":[{"id":"d1","type":"add-database","name":"db","engine":"postgres","version":"-x"}]}`, own, 400, ""},
		{"unknown op", http.MethodPut, path("p1"), `{"ops":[{"id":"x","type":"add-secret","name":"web"}]}`, own, 400, ""},
		{"unknown field", http.MethodPut, path("p1"), `{"ops":[{"id":"x","type":"connect","app":"web","database":"db","envVar":"A","value":"hunter2"}]}`, own, 400, ""},
		{"foreign field for type", http.MethodPut, path("p1"), `{"ops":[{"id":"x","type":"remove-app","name":"web","port":80}]}`, own, 400, ""},
		{"template and service ref", http.MethodPut, path("p1"), `{"ops":[{"id":"t1","type":"add-template","templateId":"wikijs","name":"wiki"},{"id":"t2","type":"add-service-ref","app":"web","target":"wiki","envVar":"WIKI_URL"}]}`, own, 200, `"templateId":"wikijs"`},
		{"template value field", http.MethodPut, path("p1"), `{"ops":[{"id":"t1","type":"add-template","templateId":"wikijs","name":"wiki","value":"hunter2"}]}`, own, 400, ""},
		{"service ref value field", http.MethodPut, path("p1"), `{"ops":[{"id":"t2","type":"add-service-ref","app":"web","target":"wiki","envVar":"WIKI_URL","value":"http://u:pw@wiki"}]}`, own, 400, ""},
		{"service ref secret-looking env name", http.MethodPut, path("p1"), `{"ops":[{"id":"t2","type":"add-service-ref","app":"web","target":"wiki","envVar":"K=sk_live_abc"}]}`, own, 400, ""},
		{"service ref to itself", http.MethodPut, path("p1"), `{"ops":[{"id":"t2","type":"add-service-ref","app":"web","target":"web","envVar":"SELF"}]}`, own, 400, ""},
		{"template id with url", http.MethodPut, path("p1"), `{"ops":[{"id":"t1","type":"add-template","templateId":"https://x/y","name":"wiki"}]}`, own, 400, ""},
		{"note round trip", http.MethodPut, path("p1"), `{"ops":[{"id":"r1","type":"remove-app","name":"web"}],"note":"ship the fix"}`, own, 200, `"note":"ship the fix"`},
		{"note with newline", http.MethodPut, path("p1"), `{"ops":[],"note":"a\nb"}`, own, 400, ""},
		{"note too long", http.MethodPut, path("p1"), `{"ops":[],"note":"` + strings.Repeat("x", 281) + `"}`, own, 400, ""},
		{"stale base hash", http.MethodPut, path("p1"), `{"ops":[],"base_hash":"deadbeef"}`, own, 409, ""},
		{"over size", http.MethodPut, path("p1"), bigOps, own, 413, ""},
		{"second project", http.MethodPut, path("p2"), valid, own, 200, ""},
		{"project cap", http.MethodPut, path("p3"), valid, own, 409, "too many"},
		{"update existing at cap", http.MethodPut, path("p2"), `{"ops":[]}`, own, 200, ""},
		{"discard", http.MethodDelete, path("p1"), "", own, 200, `"ops":[]`},
		{"gone after discard", http.MethodGet, path("p1"), "", own, 200, `"ops":[]`},
		{"cap frees after discard", http.MethodPut, path("p3"), valid, own, 200, ""},
	}
	for _, c := range cases {
		rec := h.send(c.method, c.path, c.body, "", c.cookie)
		if rec.Code != c.want || (c.has != "" && !strings.Contains(rec.Body.String(), c.has)) {
			t.Fatalf("%s: %s %s = %d %s, want %s %q", c.name, c.method, c.path, rec.Code, rec.Body.String(), strconv.Itoa(c.want), c.has)
		}
	}
}
