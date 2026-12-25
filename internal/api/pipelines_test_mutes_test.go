package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineTestMuteRoutes(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	now := time.Now().UTC()
	for _, app := range []string{"web", "other"} {
		seedScheduledTaskApp(t, db, app)
		if _, err := db.SavePipeline(ctx, store.Pipeline{ID: "p-" + app, AppName: app, Name: "ci", YAML: apiPipelineYAML, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: "r1", PipelineID: "p-web", AppName: "web", Ref: "main", Definition: apiPipelineYAML, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	cases := []store.PipelineTestCase{{Name: "breaks", Status: store.TestFailed}}
	if err := db.RecordPipelineTestResults(ctx, "p-web", "r1", "t", cases, store.PipelineTestHistoryLimits{MaxCases: 10}, now); err != nil {
		t.Fatal(err)
	}
	call := func(cookie *http.Cookie, method, path, body string, want int, into any) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		if rec.Code != want {
			t.Fatalf("%s %s status = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		if into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := "/api/v1/apps/web/pipelines/ci"
	var page pipelineTestPage
	call(cookie, http.MethodGet, base+"/tests", "", http.StatusOK, &page)
	muteURL := fmt.Sprintf("%s/tests/%d/mute", base, page.Tests[0].ID)

	call(cookie, http.MethodPost, muteURL, `{"reason":" ","days":1}`, http.StatusBadRequest, nil)
	call(cookie, http.MethodPost, muteURL, `{"reason":"x","days":0}`, http.StatusBadRequest, nil)
	call(cookie, http.MethodPost, muteURL, `{"reason":"x","days":31}`, http.StatusBadRequest, nil)
	// A test id never resolves through another app's pipeline.
	call(cookie, http.MethodPost, fmt.Sprintf("/api/v1/apps/other/pipelines/ci/tests/%d/mute", page.Tests[0].ID), `{"reason":"x","days":1}`, http.StatusNotFound, nil)

	owner := storeUserWithAbilitiesForTest(t, db, "mute-owner@example.com", []string{AbilityRoot})
	for _, tok := range []store.APIToken{
		{ID: "mute-ownerless", Name: "ownerless", TokenHash: hashToken("mute-ownerless"), Abilities: []string{AbilityRoot}},
		{ID: "mute-agent", Name: "agent", TokenHash: hashToken("mute-agent"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot"},
		{ID: "mute-owned", Name: "owned", TokenHash: hashToken("mute-owned"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID},
	} {
		want := http.StatusForbidden
		if tok.ID == "mute-owned" {
			want = http.StatusCreated
		}
		if err := db.SaveAPIToken(ctx, tok); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, muteURL, `{"reason":"x","days":1}`, tok.ID))
		if rec.Code != want {
			t.Fatalf("mute with token %s = %d, want %d: %s", tok.ID, rec.Code, want, rec.Body.String())
		}
	}

	var mute pipelineTestMute
	call(cookie, http.MethodPost, muteURL, `{"reason":"slow disk","days":3}`, http.StatusCreated, &mute)
	call(cookie, http.MethodGet, base+"/tests", "", http.StatusOK, &page)
	if len(page.Mutes) != 1 || page.Tests[0].Mute == nil || page.Tests[0].Mute.Reason != "slow disk" {
		t.Fatalf("mute not visible: %+v", page)
	}

	reader := storeUserWithAbilitiesForTest(t, db, "mute-reader@example.com", []string{AbilityRead})
	readerCookie := sessionCookieForTest(t, rt, reader.ID)
	unmuteURL := fmt.Sprintf("%s/test-mutes/%d", base, mute.ID)
	call(readerCookie, http.MethodPost, muteURL, `{"reason":"x","days":1}`, http.StatusForbidden, nil)
	call(readerCookie, http.MethodDelete, unmuteURL, "", http.StatusForbidden, nil)

	call(cookie, http.MethodDelete, fmt.Sprintf("/api/v1/apps/other/pipelines/ci/test-mutes/%d", mute.ID), "", http.StatusNotFound, nil)
	call(cookie, http.MethodDelete, unmuteURL, "", http.StatusNoContent, nil)
	call(cookie, http.MethodDelete, unmuteURL, "", http.StatusNotFound, nil)
}
