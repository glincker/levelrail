package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ofrep"
	"github.com/glincker/levelrail/internal/store"
)

func TestOFREPEvaluate(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	now := time.Now().UTC()
	for _, f := range []store.FeatureFlag{
		{ID: "ff_on", Key: "on", Name: "on", ServiceName: "web", Enabled: true, RolloutPercentage: 100, CreatedAt: now, UpdatedAt: now},
		{ID: "ff_off", Key: "off", Name: "off", ServiceName: "web", RolloutPercentage: 100, CreatedAt: now, UpdatedAt: now},
		{ID: "ff_rule", Key: "rule", Name: "rule", ServiceName: "web", Enabled: true, CreatedAt: now, UpdatedAt: now,
			Rules: []store.FeatureFlagRule{{Attribute: "plan", Operator: store.FeatureFlagOperatorEquals, Values: []string{"pro"}}}},
	} {
		if err := db.SaveFeatureFlag(t.Context(), f); err != nil {
			t.Fatal(err)
		}
	}
	mux := rt.Handler()

	for _, tc := range []struct {
		key, context string
		status       int
		reason, code string
		value        bool
	}{
		{key: "on", context: `{}`, status: http.StatusOK, reason: ofrep.ReasonStatic, value: true},
		{key: "off", context: `{}`, status: http.StatusOK, reason: ofrep.ReasonDisabled},
		{key: "rule", context: `{"plan":"pro"}`, status: http.StatusOK, reason: ofrep.ReasonTargetingMatch, value: true},
		{key: "missing", context: `{}`, status: http.StatusNotFound, code: ofrep.CodeFlagNotFound},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/ofrep/v1/evaluate/flags/"+tc.key, `{"context":`+tc.context+`}`))
		var got struct {
			Reason, ErrorCode string
			Value             bool
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: %v %s", tc.key, err, rec.Body)
		}
		if rec.Code != tc.status || got.Reason != tc.reason || got.ErrorCode != tc.code || got.Value != tc.value {
			t.Errorf("%s: %d %s", tc.key, rec.Code, rec.Body)
		}
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ofrep/v1/evaluate/flags/on", strings.NewReader(`{"context":{}}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no credentials: %d %s", rec.Code, rec.Body)
	}
}

func TestOFREPEvaluateAll(t *testing.T) {
	rt, db := newTestRouter(t)
	seedScheduledTaskApp(t, db, "web")
	seedScheduledTaskApp(t, db, "api")
	now := time.Now().UTC()
	for _, f := range []store.FeatureFlag{
		{ID: "ff_web", Key: "web-flag", Name: "web", ServiceName: "web", Enabled: true, RolloutPercentage: 100, CreatedAt: now, UpdatedAt: now},
		{ID: "ff_api", Key: "api-flag", Name: "api", ServiceName: "api", Enabled: true, RolloutPercentage: 100, CreatedAt: now, UpdatedAt: now},
	} {
		if err := db.SaveFeatureFlag(t.Context(), f); err != nil {
			t.Fatal(err)
		}
	}
	denyTokenFor(t, db, AbilityRead, "app:api")
	mux := rt.Handler()
	call := func(etag string) *httptest.ResponseRecorder {
		req := bearerRequest(http.MethodPost, "/ofrep/v1/evaluate/flags", `{"context":{}}`, "tok-ws")
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := call("")
	var got ofrep.Bulk
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v %s", err, rec.Body)
	}
	if rec.Code != http.StatusOK || len(got.Flags) != 1 || got.Flags[0].Key != "web-flag" || !got.Flags[0].Value {
		t.Fatalf("bulk = %d %s", rec.Code, rec.Body)
	}
	etag := rec.Header().Get("ETag")
	if again := call(etag); etag == "" || again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("unchanged set = %d %s, etag %q", again.Code, again.Body, etag)
	}
}
