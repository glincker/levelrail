package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

const testSourceMap = `{"version":3,"sourceRoot":"src","sources":["a.ts","b.ts"],"names":["boom"],` +
	`"sourcesContent":["SECRET"],"mappings":"AAAA,UAEIA;ECCJ"}`

func TestSourceMapUploadResolveAndDelete(t *testing.T) {
	rt, db, tel := newErrorRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	ctx := context.Background()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	raw := `{"platform":"javascript","exception":{"values":[{"type":"Error","value":"x","stacktrace":{"frames":[` +
		`{"filename":"https://x.test/assets/app.js?v=1","function":"t","lineno":1,"colno":11},` +
		`{"filename":"https://x.test/assets/app.js","function":"n","lineno":2,"colno":3},` +
		`{"filename":"https://x.test/assets/other.js","function":"r","lineno":1,"colno":9,"module":7}]}}]}}`
	if _, err := tel.WriteErrorEvent(ctx, telemetry.ErrorEvent{
		ResourceID: "service:web", Fingerprint: "f1", Title: "Error: x", Level: "error", EventID: "e1",
		TimestampNs: time.Now().UnixNano(), Release: "v1", Raw: raw,
	}, 5); err != nil {
		t.Fatal(err)
	}
	detail := func() errorEventResource {
		t.Helper()
		rec := do(http.MethodGet, "/api/v1/apps/web/errors/f1", "")
		var got errorIssueResource
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil || len(got.Events) != 1 || len(got.Events[0].Exceptions) != 1 {
			t.Fatalf("detail = %d %+v %v", rec.Code, got, err)
		}
		return got.Events[0]
	}

	before := detail()
	if f := before.Exceptions[0].Frames[0]; f.SourceMapped || f.Lineno != 1 || f.Colno != 11 {
		t.Fatalf("unmapped frame = %+v", f)
	}
	if !slices.Equal(before.MissingSourceMaps, []string{"app.js", "other.js"}) {
		t.Fatalf("missing = %v", before.MissingSourceMaps)
	}

	const base = "/api/v1/apps/web/sourcemaps"
	for _, bad := range []string{base + "?file=app.js", base + "?release=v1&file=a/app.js", base + "?release=v1&file=.."} {
		if rec := do(http.MethodPut, bad, testSourceMap); rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT %s = %d", bad, rec.Code)
		}
	}
	if rec := do(http.MethodPut, base+"?release=v1&file=app.js", "{}"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad map = %d", rec.Code)
	}
	if rec := do(http.MethodPut, "/api/v1/apps/nope/sourcemaps?release=v1&file=app.js", testSourceMap); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown app = %d", rec.Code)
	}
	if rec := do(http.MethodPut, base+"?release=v1&file=app.js", testSourceMap); rec.Code != http.StatusOK {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	stored, ok, err := tel.GetSourceMap(ctx, "service:web", "v1", "app.js")
	if err != nil || !ok || strings.Contains(string(stored), "SECRET") {
		t.Fatalf("stored = %s %v %v", stored, ok, err)
	}

	after := detail()
	first, second := after.Exceptions[0].Frames[0], after.Exceptions[0].Frames[1]
	if !first.SourceMapped || first.Filename != "src/a.ts" || first.Lineno != 3 || first.Colno != 5 || first.Function != "t" {
		t.Fatalf("first = %+v", first)
	}
	if !second.SourceMapped || second.Filename != "src/b.ts" || second.Lineno != 4 || second.Function != "boom" ||
		second.Generated == nil || second.Generated.Function != "n" || second.Generated.Lineno != 2 {
		t.Fatalf("second = %+v", second)
	}
	if !slices.Equal(after.MissingSourceMaps, []string{"other.js"}) {
		t.Fatalf("missing after = %v", after.MissingSourceMaps)
	}

	rec := do(http.MethodGet, base, "")
	var list sourceMapListResource
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil || len(list.SourceMaps) != 1 {
		t.Fatalf("list = %d %+v %v", rec.Code, list, err)
	}
	if rec := do(http.MethodDelete, base, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete without release = %d", rec.Code)
	}
	if rec := do(http.MethodDelete, base+"?release=v1", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodDelete, base+"?release=v1", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete again = %d", rec.Code)
	}

	if rec := do(http.MethodPut, base+"?release=v2&file=app.js", testSourceMap); rec.Code != http.StatusOK {
		t.Fatalf("upload v2 = %d", rec.Code)
	}
	rt.dropDeletedAppSourceMaps(ctx, "web", time.Now().Add(-time.Hour))
	if got, _ := tel.ListSourceMaps(ctx, "service:web", ""); len(got) != 1 {
		t.Fatalf("an older delete removed newer maps: %v", got)
	}
	rt.dropAppSourceMaps(ctx, "web")
	if got, _ := tel.ListSourceMaps(ctx, "service:web", ""); len(got) != 0 {
		t.Fatalf("maps survived app delete: %v", got)
	}
}

func TestSourceMapUploadSizeLimit(t *testing.T) {
	t.Setenv("APP_ERROR_SOURCEMAP_MAX_BYTES", "1024")
	rt, db, tel := newErrorRouter(t)
	rt.runtimeSettings = runtimesettings.New(nil, os.LookupEnv)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	big := `{"version":3,"sources":["a"],"mappings":"AAAA","x":"` + strings.Repeat("a", 2000) + `"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/sourcemaps?release=v1&file=app.js", big))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize = %d %s", rec.Code, rec.Body)
	}
	if got, _ := tel.ListSourceMaps(context.Background(), "service:web", ""); len(got) != 0 {
		t.Fatalf("stored an oversize map: %v", got)
	}
}
