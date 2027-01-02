package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestStatusPage_ResponseChartIsOptInAndHidesTargets(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	seedApp(t, db, "secret-internal-app")
	apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":true,"title":"Acme"}`)
	apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/components", `{"kind":"app","target":"secret-internal-app","display_name":"Payments"}`)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 3 {
		if err := db.SaveProbeResult(t.Context(), store.ProbeResult{App: "secret-internal-app", Kind: application.ProbeKindLiveness,
			Target: "http://10.0.0.9:8080/healthz", Outcome: application.ProbePass, At: at.Add(time.Duration(i) * time.Minute), LatencyMS: 10}, 50); err != nil {
			t.Fatal(err)
		}
	}

	if body := publicGet(rt, "/public/status").Body.String(); strings.Contains(body, "<svg") {
		t.Error("chart shown without opt-in")
	}
	rt.runtimeSettings = runtimesettings.New(nil, func(k string) (string, bool) {
		if k == "APP_STATUS_RESPONSE_CHART" {
			return "true", true
		}
		return "", false
	})
	body := publicGet(rt, "/public/status").Body.String()
	if !strings.Contains(body, "<polyline") || !strings.Contains(body, "Payments response time") {
		t.Errorf("chart missing:\n%s", body)
	}
	for _, leak := range []string{"secret-internal-app", "10.0.0.9", "healthz", "<script"} {
		if strings.Contains(body, leak) {
			t.Errorf("public page leaks %q", leak)
		}
	}
}
