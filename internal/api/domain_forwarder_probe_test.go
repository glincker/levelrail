package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestDomainForwarderTest(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer target.Close()
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	env := map[string]string{"APP_FORWARDER_ALLOW_LOOPBACK": "true"}
	rt.domainPolicy.getenv = func(k string) string { return env[k] }
	const path = "/api/v1/apps/web/domains/app.example.com/forwarders/test"
	rule := `{"match":{"kind":"prefix","path":"/docs"},"action":"url","url":"` + target.URL + `/private"}`

	rec := doPolicy(t, rt, cookie, http.MethodPost, path, rule)
	var got ingress.ForwardProbeResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 || !got.OK || got.Status != 200 || hits.Load() != 1 {
		t.Fatalf("test = %d %s hits=%d", rec.Code, rec.Body.String(), hits.Load())
	}
	rows, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{Action: "domain_forwarder.test"})
	wantDetail := `{"domain":"app.example.com","target":"` + strings.TrimPrefix(target.URL, "http://") + `"}`
	if err != nil || len(rows) != 1 || rows[0].Detail != wantDetail {
		t.Fatalf("audit rows = %+v err=%v, want one with %s", rows, err, wantDetail)
	}
	if _, found, _ := db.GetDomainTrafficPolicy(t.Context(), "app.example.com", "forwarders"); found {
		t.Fatal("testing a target saved the rule")
	}

	for name, tt := range map[string]struct {
		path, body string
		code       int
	}{
		"not an external rule":  {path, `{"match":{"kind":"prefix","path":"/x"},"action":"redirect","url":"https://a.example"}`, 400},
		"unknown field":         {path, `{"nope":1}`, 400},
		"body over the limit":   {path, `{"url":"` + strings.Repeat("a", maxPolicyBody) + `"}`, 400},
		"invalid rule":          {path, `{"match":{"kind":"prefix","path":"no-slash"},"action":"url","url":"` + target.URL + `"}`, 400},
		"someone else's domain": {"/api/v1/apps/web/domains/other.example.com/forwarders/test", rule, 404},
	} {
		if rec := doPolicy(t, rt, cookie, http.MethodPost, tt.path, tt.body); rec.Code != tt.code {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("a refused request reached the target, hits=%d", hits.Load())
	}

	env["APP_FORWARDER_ALLOW_LOOPBACK"] = ""
	rec = doPolicy(t, rt, cookie, http.MethodPost, path, rule)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "resolves to an address that is not allowed") || hits.Load() != 1 {
		t.Fatalf("blocked target = %d %s hits=%d", rec.Code, rec.Body.String(), hits.Load())
	}
}
