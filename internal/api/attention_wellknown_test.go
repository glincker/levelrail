package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wellknown"
)

func TestSecurityTxtExpiryAttention_Scoped(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	hosts := map[string]string{appA: "sec-a.attention.test", appB: "sec-b.attention.test"}
	for app, host := range hosts {
		svc := store.DesiredService{Name: app, Image: "nginx:1", Port: 80, Domains: []string{host}}
		if err := f.db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		content := "Contact: mailto:a@example.com\nExpires: " + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + "\n"
		file := store.WellKnownFile{App: app, Domain: host, Kind: wellknown.KindSecurityTxt, Content: content, UpdatedAt: time.Now()}
		if err := f.db.SetWellKnownFile(ctx, file); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/attention/feed", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("feed = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, kindSecurityTxtExpiry+":"+hosts[appA]) {
		t.Fatalf("item missing: %s", body)
	}
	if strings.Contains(body, hosts[appB]) {
		t.Fatalf("other team's domain in feed: %s", body)
	}
}
