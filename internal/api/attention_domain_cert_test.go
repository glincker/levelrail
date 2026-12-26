package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestDomainCertAttention_FirstIssueOnlyAndScoped(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	hosts := map[string]string{appA: "never-a.attention.test", appB: "never-b.attention.test"}
	for app, host := range hosts {
		svc := store.DesiredService{Name: app, Image: "nginx:1", Port: 80, Domains: []string{host}}
		if err := f.db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		ingress.DefaultACMEFailures().Record(ingress.ACMEFailure{Identifier: host, Error: "connection refused", At: time.Now()})
		t.Cleanup(func() { ingress.DefaultACMEFailures().Clear(host) })
	}
	get := func() string {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/attention/feed", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("feed = %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	body := get()
	if !strings.Contains(body, kindDomainCertFailed+":"+hosts[appA]) || !strings.Contains(body, "domains diagnose "+hosts[appA]) {
		t.Fatalf("item missing: %s", body)
	}
	if strings.Contains(body, hosts[appB]) {
		t.Fatalf("other team's domain in feed: %s", body)
	}

	ingress.DefaultACMEFailures().Record(ingress.ACMEFailure{Identifier: hosts[appA], Error: "connection refused", Renewal: true, At: time.Now()})
	if body := get(); strings.Contains(body, kindDomainCertFailed) {
		t.Fatalf("renewal failure listed twice: %s", body)
	}
}
