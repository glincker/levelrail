package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestExternalAppVolumesReportSkippedBindMounts(t *testing.T) {
	rt, db, _, _ := newExternalAppRouter(t)
	if err := db.PutExternalApp(t.Context(), store.ExternalApp{Name: "blog", ComposeProject: "blog", Record: "{}"}); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	list := func(query string) []externalAppVolume {
		t.Helper()
		rec := do(t, rt, cookie, http.MethodGet, "/api/v1/external-apps/blog/volumes"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var out []externalAppVolume
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := list(""); len(got) != 0 {
		t.Fatalf("default list = %+v", got)
	}
	got := list("?include=skipped")
	if len(got) != 1 || !got[0].Skipped || got[0].Source != "/volume1/blog" || got[0].Path != "/config" || got[0].Name != "" {
		t.Fatalf("skipped = %+v", got)
	}
}
