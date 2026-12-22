package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type armImageDocker struct{ imageArch string }

func (armImageDocker) Ping(context.Context) error        { return nil }
func (armImageDocker) DaemonArch(context.Context) string { return "x86_64" }
func (d armImageDocker) InspectImageDetails(context.Context, string) (*docker.ImageDetails, error) {
	return &docker.ImageDetails{Arch: d.imageArch}, nil
}
func (armImageDocker) NodePlatform(context.Context) (docker.NodePlatform, error) {
	return docker.NodePlatform{Arch: "amd64", OS: "linux"}, nil
}

func TestRollbackArchRefusesForeignRelease(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, inspectResolver{id: "sha256:local"})
	rt.dockerPinger = armImageDocker{imageArch: "arm64"}
	seedTarget(t, db, store.DeployAttempt{ID: "dep_old", Image: "web:abc", ImageDigest: "sha256:local", DigestReason: store.DigestReasonLocalBuild})

	rec := rollbackTo(rt, cookie, t, "dep_old", "")
	body := rec.Body.String()
	if rec.Code != http.StatusConflict || !strings.Contains(body, "built for arm64") || !strings.Contains(body, "runs amd64") || !strings.Contains(body, "control plane server") {
		t.Fatalf("rollback = %d %s", rec.Code, body)
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil || svc.Image != "nginx:1" {
		t.Fatalf("a refused rollback changed the app: %v %v", svc, err)
	}

	named := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"web:abc","rollback":true}`))
	if named.Code != http.StatusConflict || !strings.Contains(named.Body.String(), "built for arm64") {
		t.Fatalf("named image rollback = %d %s", named.Code, named.Body.String())
	}

	rt.dockerPinger = armImageDocker{imageArch: "amd64"}
	if rec := rollbackTo(rt, cookie, t, "dep_old", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("matching arch rollback = %d %s", rec.Code, rec.Body.String())
	}
}
