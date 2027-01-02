package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestListAppNetworks(t *testing.T) {
	t.Parallel()
	declared := spec.ServiceNetwork{Name: "lan", Subnet: "172.28.5.0/24", IPv4Address: "172.28.5.10", Aliases: []string{"front"}}
	cases := []struct {
		name       string
		attached   bool
		refusal    string
		wantStatus string
		previous   bool
	}{
		{name: "applied", attached: true, wantStatus: appNetworkApplied},
		{name: "not yet joined", wantStatus: appNetworkPending},
		{name: "refused", refusal: "networks.lan: subnet overlaps another network", wantStatus: appNetworkBlocked},
		{name: "refused, previous release still serves", refusal: "networks.lan: subnet overlaps another network",
			previous: true, wantStatus: appNetworkBlocked},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := openTestDB(t)
			rt := NewRouter(discardLogger(), testBrand(), db)
			svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 8080, Replicas: 1,
				Runtime: &spec.RuntimeOptions{Networks: []spec.ServiceNetwork{declared}}}
			if err := db.SaveDesiredService(ctx, svc); err != nil {
				t.Fatal(err)
			}
			saved, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			dockerName, err := userNetworkDockerName(ctx, testBrand().ShortName, saved.AppID, declared)
			if err != nil || dockerName == "" {
				t.Fatalf("docker name = %q, err %v", dockerName, err)
			}
			state := docker.ContainerState{ID: "0123456789abcdef", Name: application.ContainerName("web", application.NameImage(*saved), ""), Running: true}
			if tc.attached {
				state.Networks = []docker.ContainerNetwork{{Name: dockerName, IPAddress: "172.28.5.10"}}
			}
			states := []docker.ContainerState{state}
			if tc.previous {
				states[0].Name = application.ContainerName("web", "img:v0", "")
				// A sibling app sharing the prefix must never be listed.
				states = append(states, docker.ContainerState{ID: "fedcba9876543210",
					Name: application.ContainerName("web-api", "img:v1", ""), Running: true})
			}
			fake := &fakeExecAppRuntime{listByPrefixResult: states}
			rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
			if tc.refusal != "" {
				err = db.UpsertConditions(ctx, applicationControllerName("web"), []reconcile.Condition{{
					Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: networkRefusedReason, Message: tc.refusal,
				}})
				if err != nil {
					t.Fatal(err)
				}
			}

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/apps/web/networks", ""))
			var got appNetworksResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("status %d, decode %v", rec.Code, err)
			}
			if len(got.Networks) != 1 || got.Networks[0].Status != tc.wantStatus || got.BlockedReason != tc.refusal {
				t.Fatalf("got %+v", got)
			}
			if tc.attached && (len(got.Networks[0].Attachments) != 1 || got.Networks[0].Attachments[0].IP != "172.28.5.10") {
				t.Fatalf("attachments = %+v", got.Networks[0].Attachments)
			}
			if tc.previous {
				a := got.Networks[0].Attachments
				if len(a) != 1 || a[0].Container != states[0].Name || !a[0].Detached {
					t.Fatalf("attachments = %+v", a)
				}
			}
		})
	}
}

func TestPreviewCompose_RefusesUndeclaredNetworkNamingIt(t *testing.T) {
	t.Parallel()
	got := previewCompose([]byte("services:\n  web:\n    image: nginx\n    networks:\n      lan:\n        ipv4_address: 172.28.5.10\n"), nil, false)
	if got.Valid || !strings.Contains(strings.Join(got.Errors, "\n"), "networks.lan") {
		t.Fatalf("valid=%v errors=%v", got.Valid, got.Errors)
	}
}

func TestAuthzDeny_AppNetworksHiddenFromOtherTeam(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	lan := spec.ServiceNetwork{Name: "teamlan", IPv4Address: "172.28.5.10", Subnet: "172.28.5.0/24"}
	for _, app := range []string{appA, appB} {
		svc, err := f.db.GetDesiredService(ctx, app)
		if err != nil {
			t.Fatal(err)
		}
		svc.Runtime = &spec.RuntimeOptions{Networks: []spec.ServiceNetwork{lan}}
		if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
			t.Fatal(err)
		}
	}
	for _, role := range allTeamRoles {
		cookie := withCookie(f.cookies[role])
		code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/apps/"+appA+"/networks", "", cookie)
		if code != http.StatusOK || !strings.Contains(body, "172.28.5.10") {
			t.Errorf("%s own app = %d %s", role, code, body)
		}
		code, body = teamDo(t, f.rt, http.MethodGet, "/api/v1/apps/"+appB+"/networks", "", cookie)
		if (code != http.StatusForbidden && code != http.StatusNotFound) || strings.Contains(body, "teamlan") || strings.Contains(body, "172.28.5.") {
			t.Errorf("%s other team app = %d %s", role, code, body)
		}
	}
}
