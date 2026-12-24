package build

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/solver/pb"
)

func setWorkFiles(t *testing.T, proxy, ca string) {
	t.Helper()
	dir := t.TempDir()
	for env, body := range map[string]string{EnvBuildProxyFile: proxy, EnvBuildCAFile: ca} {
		path := filepath.Join(dir, env)
		if body != "" {
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv(env, path)
	}
}

func testExec(t *testing.T, w workNetwork) *pb.ExecOp {
	t.Helper()
	def, err := llb.Image("alpine:3.20").Run(llb.Shlex("npm ci"), llb.AddEnv("PIP_CERT", "/own.pem")).Root().Marshal(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if def, err = w.applyRailpack(def); err != nil {
		t.Fatal(err)
	}
	for _, raw := range def.Def {
		var op pb.Op
		if err := op.UnmarshalVT(raw); err != nil {
			t.Fatal(err)
		}
		if ex := op.GetExec(); ex != nil {
			return ex
		}
	}
	t.Fatal("no exec op")
	return nil
}

func TestWorkNetworkOffByDefault(t *testing.T) {
	setWorkFiles(t, "", "")
	w := loadWorkNetwork()
	req := w.applyDockerfile(Request{})
	if req.BuildArgs != nil || req.Secrets != nil || len(w.dockerfileNotes()) != 0 {
		t.Fatalf("changed a build with nothing set: %+v", req)
	}
	ex := testExec(t, w)
	if ex.Meta.ProxyEnv != nil || len(ex.Mounts) != 1 {
		t.Fatalf("changed an exec with nothing set: %v", ex)
	}
}

func TestWorkNetworkProxyAndCA(t *testing.T) {
	setWorkFiles(t, "HTTP_PROXY=http://proxy.corp:3128\nHTTPS_PROXY=http://proxy.corp:3128\nNO_PROXY=localhost\n", "PEM BUNDLE\n")
	w := loadWorkNetwork()
	req := w.applyDockerfile(Request{BuildArgs: map[string]string{"NO_PROXY": "mine"}})
	if req.BuildArgs["HTTPS_PROXY"] != "http://proxy.corp:3128" || req.BuildArgs["http_proxy"] == "" || req.BuildArgs["NO_PROXY"] != "mine" {
		t.Fatalf("build args: %v", req.BuildArgs)
	}
	if string(req.Secrets[CASecretID]) != "PEM BUNDLE\n" {
		t.Fatalf("secrets: %v", req.Secrets)
	}
	ex := testExec(t, w)
	if ex.Meta.ProxyEnv.GetHttpsProxy() != "http://proxy.corp:3128" || len(ex.Mounts) != 2 || ex.Mounts[1].MountType != pb.MountType_SECRET || ex.Mounts[1].Output != -1 {
		t.Fatalf("exec: %v", ex)
	}
	if !slices.Contains(ex.Meta.Env, "SSL_CERT_FILE="+caSecretPath) || slices.Contains(ex.Meta.Env, "PIP_CERT="+caSecretPath) {
		t.Fatalf("env: %v", ex.Meta.Env)
	}
}

func TestWorkNetworkAppProxyArgWinsInAnyCase(t *testing.T) {
	setWorkFiles(t, "HTTP_PROXY=http://proxy.corp:3128\nHTTPS_PROXY=http://proxy.corp:3128\nNO_PROXY=localhost\n", "")
	args := loadWorkNetwork().applyDockerfile(Request{BuildArgs: map[string]string{"HTTP_PROXY": "mine", "no_proxy": "own"}}).BuildArgs
	want := map[string]string{"HTTP_PROXY": "mine", "no_proxy": "own", "HTTPS_PROXY": "http://proxy.corp:3128", "https_proxy": "http://proxy.corp:3128"}
	if !maps.Equal(args, want) {
		t.Fatalf("build args: %v", args)
	}
}

func TestWorkNetworkNeverPassesProxyPassword(t *testing.T) {
	setWorkFiles(t, "HTTP_PROXY=http://bob:s3cret@proxy.corp:3128\nHTTPS_PROXY=http://bob:s3cret@proxy.corp:3128\nNO_PROXY=localhost\n", "")
	w := loadWorkNetwork()
	req := w.applyDockerfile(Request{})
	notes := strings.Join(w.dockerfileNotes(), " ")
	if req.BuildArgs != nil || testExec(t, w).Meta.ProxyEnv != nil {
		t.Fatal("authenticated proxy reached a build step")
	}
	if !strings.Contains(notes, "needs a password") || strings.Contains(notes, "s3cret") {
		t.Fatalf("notes: %s", notes)
	}
}
