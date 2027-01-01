package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/proxyinstall"
	"github.com/glincker/levelrail/internal/proxyroutes"
)

func TestProxyInstallWithoutDockerIsAConflict(t *testing.T) {
	env := newProxyTestEnv(t)
	for _, body := range []string{`{}`, `{"provider":"traefik","confirm":true}`} {
		code, raw := env.do(t, http.MethodPost, "/api/v1/system/proxy-integration/install", body)
		var c proxyConflict
		_ = json.Unmarshal(raw, &c)
		if code != http.StatusConflict || c.Code != "docker_unavailable" {
			t.Fatalf("body %s: got %d %s", body, code, raw)
		}
	}
}

// installRuntime is a Docker without the proxy; onPull runs while its image downloads.
type installRuntime struct {
	docker.Runtime
	onPull  func()
	onStart func()
	locals  []docker.LocalContainer
	created int
}

func (r *installRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return nil, nil
}

func (r *installRuntime) ListLocalContainers(context.Context) ([]docker.LocalContainer, error) {
	return r.locals, nil
}

func (r *installRuntime) EnsureImageID(context.Context, string) (string, bool, error) {
	r.onPull()
	return "sha256:1", true, nil
}

func (r *installRuntime) Create(context.Context, docker.ContainerSpec) (string, error) {
	r.created++
	return "id1", nil
}

func (r *installRuntime) Start(context.Context, string) error { r.onStart(); return nil }

func TestProxyInstallPullsBeforeTheSetupLock(t *testing.T) {
	for _, tc := range []struct {
		name      string
		portTaken bool
		outcome   fixit.OutcomeStatus
		created   int
	}{
		{"installs", false, fixit.OutcomeFixed, 1},
		{"port taken during the pull", true, fixit.OutcomeCannotFixHere, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newProxyTestEnv(t)
			env.det.Kind = ""
			env.rt.fixit.store = env.db
			env.rt.dataDir = t.TempDir()
			env.rt.doctorHTTPSPort = 8443
			env.rt.brand = &brand.Brand{ShortName: "acme"}
			mu := &env.rt.proxyIntegration.setupMu
			pulls := 0
			run := &installRuntime{}
			run.onPull = func() {
				pulls++
				if !mu.TryLock() {
					t.Error("the setup lock is held during the pull")
				} else {
					mu.Unlock()
				}
				if tc.portTaken {
					run.locals = []docker.LocalContainer{{Name: "other", Running: true, Published: []int{80}}}
				}
			}
			run.onStart = func() {
				if mu.TryLock() {
					mu.Unlock()
					t.Error("the container starts without the setup lock")
				}
				env.det.Kind = proxyroutes.KindTraefik
			}
			env.rt.execRuntime = func(string) (docker.Runtime, error) { return run, nil }
			const path = "/api/v1/system/proxy-integration/install"
			if code, raw := env.do(t, http.MethodPost, path, `{}`); code != http.StatusOK || pulls != 0 {
				for _, refusal := range []string{proxyinstall.CodePortBusy, proxyinstall.CodeInContainer} {
					if strings.Contains(string(raw), `"code":"`+refusal+`"`) {
						t.Skipf("this host cannot take the plan: %s", raw)
					}
				}
				t.Fatalf("plan: %d %s, pulls %d", code, raw, pulls)
			}
			code, raw := env.do(t, http.MethodPost, path, `{"confirm":true}`)
			var res proxyInstallResponse
			if err := json.Unmarshal(raw, &res); err != nil || code != http.StatusOK || res.Outcome != string(tc.outcome) {
				t.Fatalf("install: %d %s", code, raw)
			}
			if pulls != 1 || run.created != tc.created {
				t.Errorf("pulls %d, created %d, want 1 and %d", pulls, run.created, tc.created)
			}
		})
	}
}
