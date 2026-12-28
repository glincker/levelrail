package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestComposeDeployWithoutDomainUsesAutomaticAddress(t *testing.T) {
	const body = `services:
  n8n:
    image: n8nio/n8n:1
    ports: ["5678"]
    environment:
      WEBHOOK_URL: ${SERVICE_URL_N8N:-http://localhost:5678}
      HOST: ${SERVICE_FQDN_N8N:-localhost}
`
	const host = "flow-n8n.203-0-113-5.sslip.io"
	for name, tc := range map[string]struct {
		off           bool
		wantURL, want string
	}{
		"automatic address":  {false, "https://" + host, host},
		"automatic disabled": {true, "http://localhost:5678", "localhost"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			rt.publicHost = "203.0.113.5"
			cookie := loginTestSession(t, rt, db)
			ctx := context.Background()
			if err := db.UpdateIngressSettings(ctx, store.IngressSettings{FallbackDomainsDisabled: tc.off}); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/flow/compose", body))
			if rec.Code != http.StatusOK {
				t.Fatalf("got %d %s", rec.Code, rec.Body.String())
			}
			svc, err := db.GetDesiredService(ctx, "flow-n8n")
			if err != nil {
				t.Fatal(err)
			}
			if svc.Env["WEBHOOK_URL"] != tc.wantURL || svc.Env["HOST"] != tc.want {
				t.Fatalf("env = %v, want url %s host %s", svc.Env, tc.wantURL, tc.want)
			}
		})
	}
}
