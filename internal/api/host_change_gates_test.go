package api

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hostactions"
	"github.com/glincker/levelrail/internal/hostconfig"
	"github.com/glincker/levelrail/internal/store"
)

type memHostSecrets map[string]string

func (m memHostSecrets) SetValue(_ context.Context, _, key, v string) error {
	m[key] = v
	return nil
}

func (m memHostSecrets) Resolve(_ context.Context, _, key string) (string, error) { return m[key], nil }

func (m memHostSecrets) DeleteValue(_ context.Context, _, key string) error {
	delete(m, key)
	return nil
}

func TestHostChangesNeedStepUp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o750); err != nil {
		t.Fatal(err)
	}
	hosts := filepath.Join(root, "etc", "hosts")
	if err := os.WriteFile(hosts, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt.hostConfig = &hostconfig.Service{Store: db, Secrets: memHostSecrets{}, Logger: slog.New(slog.DiscardHandler), Root: root,
		Limits: func(context.Context) hostconfig.Limits { return hostconfig.Limits{Retain: 5, MaxFile: 1 << 20} }}
	snap, _, err := rt.hostConfig.Capture(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hosts, []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "n1", Status: store.NodeStatusOnline}); err != nil {
		t.Fatal(err)
	}
	rt.localNodeID = "n1"
	ran := 0
	rt.serverAccounts = &hostactions.Accounts{Store: db, Root: root, Window: func(context.Context) time.Duration { return time.Hour },
		Run: func(context.Context, string, ...string) error {
			ran++
			return nil
		}}
	for _, tc := range []struct{ path, body string }{
		{"/api/v1/host-config/snapshots/" + snap.ID + "/restore", `{"path":"etc/hosts","confirm":"etc/hosts"}`},
		{"/api/v1/nodes/n1/accounts/actions", `{"action":"lock","username":"ada"}`},
		{"/api/v1/nodes/n1/accounts/actions", `{"action":"remove_key","username":"ada","fingerprint":"SHA256:x"}`},
	} {
		if rec := apiDo(t, rt, cookie, http.MethodPost, tc.path, tc.body); !strings.Contains(rec.Body.String(), hubStepUpRequiredCode) {
			t.Errorf("%s %s = %d %s", tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}
	if got, err := os.ReadFile(hosts); err != nil || string(got) != "two\n" || ran != 0 { //nolint:gosec // file in the test temp dir
		t.Fatalf("hosts = %q, %v, ran %d", got, err, ran)
	}
}

func TestNodeDenyCoversBMCAndProfileTargets(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, id := range []string{"n1", "n2"} {
		if err := db.SaveNode(ctx, store.Node{ID: id, Name: "box-" + id, Status: store.NodeStatusOnline}); err != nil {
			t.Fatal(err)
		}
	}
	u := storeUserWithAbilitiesForTest(t, db, "ops@example.com", []string{AbilityRoot})
	attachTestPolicy(t, db, "deny-n2", "Deny", "*", "node:n2", store.PrincipalTypeUser, u.ID)
	cookie := sessionCookieForTest(t, rt, u.ID)
	for _, tc := range []struct {
		method, path, body string
		refused            bool
	}{
		{http.MethodGet, "/api/v1/nodes/n1/bmc", "", false},
		{http.MethodGet, "/api/v1/nodes/n2/bmc", "", true},
		{http.MethodPost, "/api/v1/nodes/n1/profile/preview", `{"targets":["n2"]}`, true},
		{http.MethodPost, "/api/v1/nodes/n2/profile/preview", `{"targets":["n1"]}`, true},
	} {
		rec := apiDo(t, rt, cookie, tc.method, tc.path, tc.body)
		if (rec.Code == http.StatusForbidden) != tc.refused {
			t.Errorf("%s %s %s = %d %s", tc.method, tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}
}

func TestPatchSafetyIsReadWhereItIsSaved(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveNode(context.Background(), store.Node{ID: "n1", Name: "n1", Status: store.NodeStatusOnline}); err != nil {
		t.Fatal(err)
	}
	rt.localNodeID = "n1"
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/nodes/n1/patch-safety", `{"enabled":true}`); rec.Code >= 300 {
		t.Fatalf("save = %d %s", rec.Code, rec.Body.String())
	}
	if on, err := db.PatchSafetyEnabled(context.Background(), NodeGuardrailLocalID); err != nil || !on {
		t.Fatalf("the apply reads %v, %v", on, err)
	}
}

type fakeVolumeContainers struct {
	DockerPinger
	list   []docker.LocalContainer
	policy string
}

func (f fakeVolumeContainers) ListLocalContainers(context.Context) ([]docker.LocalContainer, error) {
	return f.list, nil
}

func (f fakeVolumeContainers) InspectLocalContainer(context.Context, string) (docker.LocalContainer, error) {
	return docker.LocalContainer{RestartPolicy: f.policy}, nil
}

func TestVolumeUsersSeesEveryWayIn(t *testing.T) {
	const path = "/var/lib/docker/volumes/data/_data"
	for name, tc := range map[string]struct {
		c      docker.LocalContainer
		policy string
		used   bool
	}{
		"named":           {docker.LocalContainer{Running: true, Mounts: []docker.ContainerMount{{Volume: "data"}}}, "", true},
		"folder inside":   {docker.LocalContainer{Running: true, Mounts: []docker.ContainerMount{{Source: path + "/pg"}}}, "", true},
		"folder above":    {docker.LocalContainer{Running: true, Mounts: []docker.ContainerMount{{Source: "/var/lib/docker"}}}, "", true},
		"whole host":      {docker.LocalContainer{Running: true, Mounts: []docker.ContainerMount{{Source: "/"}}}, "", true},
		"other volume":    {docker.LocalContainer{Running: true, Mounts: []docker.ContainerMount{{Volume: "data2", Source: path + "2"}}}, "", false},
		"restarting":      {docker.LocalContainer{Active: true, Mounts: []docker.ContainerMount{{Volume: "data"}}}, "", true},
		"stopped":         {docker.LocalContainer{Mounts: []docker.ContainerMount{{Volume: "data"}}}, "unless-stopped", false},
		"restarts itself": {docker.LocalContainer{Mounts: []docker.ContainerMount{{Volume: "data"}}}, "always", true},
	} {
		rt := &Router{dockerPinger: fakeVolumeContainers{list: []docker.LocalContainer{tc.c}, policy: tc.policy}}
		users, err := rt.volumeUsers(context.Background(), "data", path)
		if err != nil || (len(users) > 0) != tc.used {
			t.Errorf("%s: %v, %v", name, users, err)
		}
	}
}
