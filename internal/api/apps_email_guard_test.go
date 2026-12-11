package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppEmailRoutes_NeedRoot(t *testing.T) {
	rt, db := newTestRouter(t)
	token := seedMatrixToken(t, db, "writer", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	// An IAM Allow for root on this one app must not be enough either.
	if err := db.SavePolicy(t.Context(), store.Policy{ID: "pol_allow", Name: "allow", Document: `{"Statement":[{"Effect":"Allow","Action":["root"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(t.Context(), "att_allow", "pol_allow", store.PrincipalTypeToken, "writer"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodPut, "/api/v1/apps/web/email"},
		{http.MethodDelete, "/api/v1/apps/web/email"},
		{http.MethodPost, "/api/v1/apps/web/email/test"},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		if got := servePolicy(rt, req).Code; got != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", c.method, c.path, got)
		}
	}
}

func TestAppEmailTestLimiter_ReadsSetting(t *testing.T) {
	rt, _ := newTestRouter(t)
	l := rt.appEmailTestLimiter()
	limit := runtimesettings.ClampLimit(runtimesettings.KeyEmailAppTestPerHour, 0)
	for i := 0; i < limit; i++ {
		if ok, _ := l.allow("u1"); !ok {
			t.Fatalf("send %d refused below the limit %d", i, limit)
		}
	}
	if ok, _ := l.allow("u1"); ok {
		t.Fatal("send over the limit allowed")
	}
}

// unusedSecrets is never called: an unauthenticated relay stores no credential.
type unusedSecrets struct{ EmailSecretsStore }

func TestRefuseBreakingAttached(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := t.Context()
	rt.emailSecrets = unusedSecrets{}
	old := store.EmailProvider{ID: "prov_1", Role: store.EmailRolePrimary, Enabled: true, Name: "relay", Backend: store.EmailBackendSMTP, SMTPHost: "h", SMTPPort: 587}
	if err := db.UpsertEmailProvider(ctx, old); err != nil {
		t.Fatal(err)
	}
	next := old
	next.Backend = store.EmailBackendMailgun
	if err := rt.refuseBreakingAttached(ctx, old, next, nil); err != nil {
		t.Fatalf("nothing attached: %v", err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddAppEmailAttachment(ctx, store.AppEmailAttachment{AppName: "web", ProviderID: old.ID, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"type change": rt.refuseBreakingAttached(ctx, old, next, nil),
		"delete":      rt.refuseDroppingAttached(ctx, old.ID),
	} {
		if !errors.Is(err, errEmailProviderInUse) {
			t.Errorf("%s: err = %v, want in use", name, err)
		}
	}
}

func TestSetBetaFeature_MailOffWaitsForBroadcasts(t *testing.T) {
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	rt, db := newTestRouter(t)
	b := store.MailBroadcast{ID: "b1", Subject: "s", Status: store.MailBroadcastScheduled, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := db.CreateMailBroadcast(t.Context(), b, nil); err != nil {
		t.Fatal(err)
	}
	token := seedMatrixToken(t, db, "root", []string{AbilityRoot})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings/beta-features/mail", strings.NewReader(`{"enabled":false}`))
	req.Header.Set("Authorization", "Bearer "+token)
	if got := servePolicy(rt, req).Code; got != http.StatusConflict {
		t.Fatalf("status = %d, want 409", got)
	}
}
