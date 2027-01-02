package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppLogDrainRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/apps/web/log-drain"},
		{http.MethodPut, "/api/v1/apps/web/log-drain"},
		{http.MethodDelete, "/api/v1/apps/web/log-drain"},
	})
}

func TestHandleSetAppLogDrain(t *testing.T) {
	tests := []struct {
		name       string
		seedApp    bool
		body       string
		wantStatus int
	}{
		{
			name:       "app not found",
			seedApp:    false,
			body:       `{"type":"http","target":"https://collector.example.com","enabled":true}`,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "invalid type",
			seedApp:    true,
			body:       `{"type":"carrier-pigeon","target":"https://collector.example.com","enabled":true}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "http drain requires target",
			seedApp:    true,
			body:       `{"type":"http","target":"","enabled":true}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid body",
			seedApp:    true,
			body:       `not json`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "http drain succeeds",
			seedApp:    true,
			body:       `{"type":"http","target":"https://collector.example.com/ingest","enabled":true}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "syslog drain succeeds with empty target",
			seedApp:    true,
			body:       `{"type":"syslog","target":"","enabled":true}`,
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			if tt.seedApp {
				seedWebAppForTest(t, db)
			}

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain", tt.body))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestHandleSetAppLogDrain_PersistsAndRoundTrips(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain", `{"type":"http","target":"https://collector.example.com/ingest","enabled":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var got logDrainResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode PUT response: %v", err)
	}
	if got.AppName != "web" || got.Type != store.LogDrainHTTP || got.Target != "https://collector.example.com/ingest" || !got.Enabled {
		t.Errorf("PUT response = %+v", got)
	}

	saved, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if saved.LogDrain == nil || saved.LogDrain.Type != store.LogDrainHTTP || saved.LogDrain.Target != "https://collector.example.com/ingest" {
		t.Fatalf("persisted LogDrain = %+v", saved.LogDrain)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/log-drain", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var gotGet logDrainResource
	if err := json.NewDecoder(rec.Body).Decode(&gotGet); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if gotGet != got {
		t.Errorf("GET response = %+v, want %+v", gotGet, got)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET app status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var app appResource
	if err := json.NewDecoder(rec.Body).Decode(&app); err != nil {
		t.Fatalf("decode app response: %v", err)
	}
	if app.LogDrain == nil || app.LogDrain.Target != "https://collector.example.com/ingest" {
		t.Errorf("app.LogDrain = %+v, want it surfaced on the general app resource too", app.LogDrain)
	}
}

func TestHandleGetAppLogDrain_NoneConfigured(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/log-drain", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestHandleGetAppLogDrain_AppNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/missing/log-drain", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleClearAppLogDrain(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain", `{"type":"http","target":"https://collector.example.com","enabled":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web/log-drain", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	saved, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if saved.LogDrain != nil {
		t.Errorf("LogDrain = %+v, want nil after clear", saved.LogDrain)
	}
}

func TestHandleClearAppLogDrain_AppNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/missing/log-drain", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestLogDrainHeader_StoredEncryptedAndNeverEchoed(t *testing.T) {
	setter := &fakeSecretSetter{}
	rt, db := newTestRouterWithSecrets(t, setter)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)

	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain", body))
		return rec
	}
	rec := put(`{"type":"http","target":"https://c.example.com/in","enabled":true,"header_name":"Authorization","header_value":"Bearer s3cret-value"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(setter.sets) != 1 || setter.sets[0].service != "logdrain:web" || setter.sets[0].value != "Bearer s3cret-value" {
		t.Fatalf("secret not stored under the drain namespace: %+v", setter.sets)
	}
	var res logDrainResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.HeaderName != "Authorization" || !res.HeaderSet {
		t.Fatalf("response = %s", rec.Body.String())
	}

	for _, path := range []string{"/api/v1/apps/web/log-drain", "/api/v1/apps/web"} {
		get := httptest.NewRecorder()
		rt.Handler().ServeHTTP(get, authedRequest(t, cookie, http.MethodGet, path, ""))
		if strings.Contains(get.Body.String(), "s3cret-value") || strings.Contains(rec.Body.String(), "s3cret-value") {
			t.Fatalf("secret echoed by %s", path)
		}
	}

	// A blank value keeps the stored secret instead of writing again.
	setter.existsValues = map[string]bool{"logdrain:web/header": true}
	if rec := put(`{"type":"http","target":"https://c.example.com/in","enabled":false,"header_name":"Authorization"}`); rec.Code != http.StatusOK {
		t.Fatalf("keep status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(setter.sets) != 1 {
		t.Fatalf("blank value rewrote the secret: %+v", setter.sets)
	}

	for _, bad := range []string{
		`{"type":"http","target":"https://c.example.com","enabled":true,"header_name":"Bad Name","header_value":"x"}`,
		`{"type":"http","target":"https://c.example.com","enabled":true,"header_name":"Host","header_value":"x"}`,
		`{"type":"http","target":"https://c.example.com","enabled":true,"header_name":"X-Key","header_value":"a\r\nb"}`,
	} {
		if rec := put(bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d", bad, rec.Code)
		}
	}
}

func TestLogDrainHeader_TargetChangeNeedsNewValueAndMissingAppWritesNothing(t *testing.T) {
	setter := &fakeSecretSetter{}
	rt, db := newTestRouterWithSecrets(t, setter)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	put := func(app, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/"+app+"/log-drain", body))
		return rec
	}
	if rec := put("web", `{"type":"http","target":"https://a.example.com/in","enabled":true,"header_name":"Authorization","header_value":"Bearer one"}`); rec.Code != http.StatusOK {
		t.Fatalf("first put = %d %s", rec.Code, rec.Body.String())
	}
	setter.existsValues = map[string]bool{"logdrain:web/header": true}
	if rec := put("web", `{"type":"http","target":"https://other.example.com/in","enabled":true,"header_name":"Authorization"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("target change without a new value = %d, want 400", rec.Code)
	}
	before := len(setter.sets)
	if rec := put("ghost", `{"type":"http","target":"https://a.example.com/in","enabled":true,"header_name":"Authorization","header_value":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing app = %d, want 404", rec.Code)
	}
	if len(setter.sets) != before {
		t.Errorf("a secret was written for an app that does not exist: %+v", setter.sets)
	}
}

func TestLogDrainSplunk_TokenStoredNeverEchoedAndTargetChangeNeedsNewToken(t *testing.T) {
	setter := &fakeSecretSetter{}
	rt, db := newTestRouterWithSecrets(t, setter)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain", body))
		return rec
	}
	rec := put(`{"type":"splunk","target":"https://h.example.com:8088","enabled":true,"index":"main","token":"hec-s3cret"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "hec-s3cret") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var res logDrainResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Index != "main" || !res.TokenSet {
		t.Fatalf("response = %s", rec.Body.String())
	}
	if len(setter.sets) != 1 || setter.sets[0].service != "logdrain:web" || setter.sets[0].value != "hec-s3cret" {
		t.Fatalf("token not stored: %+v", setter.sets)
	}
	setter.existsValues = map[string]bool{"logdrain:web/header": true}
	if rec := put(`{"type":"splunk","target":"https://h.example.com:8088","enabled":false}`); rec.Code != http.StatusOK {
		t.Fatalf("keep = %d %s", rec.Code, rec.Body.String())
	}
	if rec := put(`{"type":"splunk","target":"https://other.example.com:8088","enabled":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("target change without token = %d, want 400", rec.Code)
	}
	if rec := put(`{"type":"http","target":"https://c.example.com","enabled":true,"token":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("token on http drain = %d, want 400", rec.Code)
	}
}

func TestLogDrainElasticsearch_CredentialStoredNeverEchoedAndRulesHold(t *testing.T) {
	setter := &fakeSecretSetter{}
	rt, db := newTestRouterWithSecrets(t, setter)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain", body))
		return rec
	}
	rec := put(`{"type":"elasticsearch","target":"https://es.example.com:9200","enabled":true,"index":"app-logs-{date}","username":"elastic","token":"es-s3cret"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "es-s3cret") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var res logDrainResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Index != "app-logs-{date}" || res.Username != "elastic" || !res.TokenSet {
		t.Fatalf("response = %s", rec.Body.String())
	}
	if len(setter.sets) != 1 || setter.sets[0].value != "es-s3cret" {
		t.Fatalf("credential not stored: %+v", setter.sets)
	}
	setter.existsValues = map[string]bool{"logdrain:web/header": true}
	if rec := put(`{"type":"elasticsearch","target":"https://es.example.com:9200","enabled":false,"index":"app-logs-{date}","username":"elastic"}`); rec.Code != http.StatusOK {
		t.Fatalf("keep = %d %s", rec.Code, rec.Body.String())
	}
	if rec := put(`{"type":"elasticsearch","target":"https://es.example.com:9200","enabled":true,"username":"other"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("username change without credential = %d, want 400", rec.Code)
	}
	if rec := put(`{"type":"elasticsearch","target":"https://es.example.com:9200","enabled":true,"index":"Bad Name","token":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad index = %d, want 400", rec.Code)
	}
	if rec := put(`{"type":"splunk","target":"https://h.example.com:8088","enabled":true,"username":"u","token":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("username on splunk = %d, want 400", rec.Code)
	}
}

func TestLogDrainCredentialRefusesADrainThatChanged(t *testing.T) {
	setter := &fakeSecretSetter{}
	rt, db := newTestRouterWithSecrets(t, setter)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain?keep_unset=true", body))
		return rec
	}
	if rec := put(`{"token":"t","expected_type":"splunk"}`); rec.Code != http.StatusConflict {
		t.Fatalf("no drain yet = %d, want 409", rec.Code)
	}
	if rec := put(`{"type":"splunk","target":"https://h.example.com:8088","enabled":true,"token":"first"}`); rec.Code != http.StatusOK {
		t.Fatalf("seed = %d %s", rec.Code, rec.Body.String())
	}
	setter.existsValues = map[string]bool{"logdrain:web/header": true}
	before := len(setter.sets)
	for name, body := range map[string]string{
		"type":   `{"token":"t","expected_type":"elasticsearch","expected_target":"https://h.example.com:8088"}`,
		"target": `{"token":"t","expected_type":"splunk","expected_target":"https://old.example.com:8088"}`,
	} {
		if rec := put(body); rec.Code != http.StatusConflict {
			t.Errorf("stale %s = %d %s, want 409", name, rec.Code, rec.Body.String())
		}
	}
	if len(setter.sets) != before {
		t.Fatalf("a credential was written for a drain the caller did not see: %+v", setter.sets)
	}
	if rec := put(`{"token":"second","expected_type":"splunk","expected_target":"https://h.example.com:8088"}`); rec.Code != http.StatusOK {
		t.Fatalf("matching = %d %s", rec.Code, rec.Body.String())
	}
}

func TestLogDrainConcurrentWritesWithOneExpectationConflict(t *testing.T) {
	setter := &fakeSecretSetter{}
	rt, db := newTestRouterWithSecrets(t, setter)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	request := func(body string) *http.Request {
		return authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/log-drain", body)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, request(`{"type":"splunk","target":"https://h.example.com:8088","token":"first"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("seed = %d %s", rec.Code, rec.Body.String())
	}

	recs := []*httptest.ResponseRecorder{httptest.NewRecorder(), httptest.NewRecorder()}
	reqs := []*http.Request{
		request(`{"type":"splunk","target":"https://a.example.com:8088","token":"a","expected_target":"https://h.example.com:8088"}`),
		request(`{"type":"splunk","target":"https://b.example.com:8088","token":"b","expected_target":"https://h.example.com:8088"}`),
	}
	handler := rt.Handler()
	var wg sync.WaitGroup
	for i := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			handler.ServeHTTP(recs[i], reqs[i])
		}()
	}
	wg.Wait()

	a, b := recs[0].Code, recs[1].Code
	if (a != http.StatusOK || b != http.StatusConflict) && (a != http.StatusConflict || b != http.StatusOK) {
		t.Fatalf("statuses = %d and %d, want one 200 and one 409", a, b)
	}
	if len(setter.sets) != 2 {
		t.Fatalf("the refused write stored a credential: %+v", setter.sets)
	}
}
