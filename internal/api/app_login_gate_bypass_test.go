package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppLoginGate_NoSideDoor(t *testing.T) {
	f := newLoginGateFixture(t)
	ctx := context.Background()
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "img:v1", Port: 8080, Domains: []string{"free.example.com"}}); err != nil {
		t.Fatal(err)
	}
	f.putLoginGate(`{"enabled":true}`, http.StatusOK)

	body := `{"rules":[{"match":{"kind":"prefix","path":"/x"},"action":"app","app":"web"}]}`
	rec := doPolicy(t, f.rt, f.cookie, http.MethodPut, "/api/v1/apps/other/domains/free.example.com/forwarders", body)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "rules[0].app") {
		t.Errorf("forward from another app = %d %s", rec.Code, rec.Body.String())
	}
	rec = doPolicy(t, f.rt, f.cookie, http.MethodPut, "/api/v1/apps/web/domains/"+testGateHost+"/forwarders", body)
	if rec.Code != http.StatusOK {
		t.Errorf("self forward = %d %s", rec.Code, rec.Body.String())
	}

	target := standalone.Target{Kind: standalone.KindContainer, Container: application.ContainerName("web", "img:v1", ""), Port: 8080}
	refused, err := f.rt.standaloneSkipsLoginGate(ctx, "side.example.com", target, "")
	if err != nil || !refused {
		t.Errorf("container target refused=%v err=%v", refused, err)
	}

	warnings := loginGateBypasses(&store.DesiredService{Port: 8080}, []store.AppStream{{ContainerPort: 8080, HostPort: 7001}, {ContainerPort: 5432, HostPort: 7002}})
	if joined := strings.Join(warnings, "\n"); !strings.Contains(joined, "7001") || !strings.Contains(joined, "7002") {
		t.Errorf("streams not listed: %s", joined)
	}
}
