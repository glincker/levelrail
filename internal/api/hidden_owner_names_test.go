package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestImageRepoRefusalNamesOnlyReadableApps(t *testing.T) {
	blind := func(string) bool { return false }
	for name, ctx := range map[string]context.Context{
		"background": context.Background(),
		"non-reader": withAppViewer(context.Background(), blind),
		"cleared":    withAppViewer(withAppViewer(context.Background(), func(string) bool { return true }), nil),
	} {
		if msg := imageRepoTakenMsg(ctx, "acme/x", "vault-app"); strings.Contains(msg, "vault-app") {
			t.Errorf("%s: %q names the owner", name, msg)
		}
	}
	reader := withAppViewer(context.Background(), func(string) bool { return true })
	if msg := imageRepoTakenMsg(reader, "acme/x", "vault-app"); !strings.Contains(msg, "app vault-app") {
		t.Errorf("reader: %q does not name the owner", msg)
	}
}

type publishedContainers struct {
	docker.Runtime
	list []docker.LocalContainer
}

func (p publishedContainers) ListLocalContainers(context.Context) ([]docker.LocalContainer, error) {
	return p.list, nil
}

func TestDomainPortsHidesUnreadableHolders(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	seedAppWithDomains(t, db, "web", "web.example.com")
	holder := application.ContainerName(hiddenOwnerApp, "secret-image", "")
	rt.execRuntime = func(string) (docker.Runtime, error) {
		return publishedContainers{list: []docker.LocalContainer{
			{Name: holder, Image: "secret-image", Running: true, Published: []int{25565}},
		}}, nil
	}
	if err := db.SaveAppStream(t.Context(), store.AppStream{ID: "s1", ServiceName: "web", ContainerPort: 25565, HostPort: 25565,
		Protocol: store.AppStreamProtocolTCP, CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	get := func(cookie *http.Cookie) string {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/domains/web.example.com/ports", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if body := get(admin); !strings.Contains(body, holder) {
		t.Fatalf("admin body = %s, want the holder named", body)
	}
	body := get(ownerBlindCookie(t, rt, db))
	if strings.Contains(body, hiddenOwnerApp) || strings.Contains(body, "secret-image") {
		t.Fatalf("non-reader body names the holder: %s", body)
	}
	if !strings.Contains(body, "another container already publishes this port") {
		t.Fatalf("non-reader body = %s, want the conflict kept", body)
	}
}
