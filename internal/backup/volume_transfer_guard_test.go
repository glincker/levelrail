package backup

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
)

// Every transfer helper variant must pass the Docker guard, or export, import and restore fail with 502.
func TestTransferHelperSpecsPassDockerGuard(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		spec := transferHelperSpec("h", "vol", readOnly)
		caps := spec.CapAdd
		if spec.Hardened {
			caps = spec.HardenedCapAdd
		}
		body, _ := json.Marshal(map[string]any{
			"Image":      spec.Image,
			"HostConfig": map[string]any{"CapDrop": []string{"ALL"}, "CapAdd": caps},
		})
		tun, _ := dockerguard.TunablesFromEnv(func(string) (string, bool) { return "", false })
		g := dockerguard.New(dockerguard.Config{
			Mode: dockerguard.ModeEnforce, Upstream: t.TempDir() + "/none.sock", Grants: dockerguard.NewGrants(), Tunables: tun,
			Policy: dockerguard.PolicyFromHardening(docker.HardeningConfig{Mode: docker.HardeningEnforce}, tun),
		})
		req := httptest.NewRequest(http.MethodPost, "/v1.47/containers/create", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, req)
		g.Close()
		if rec.Code == http.StatusForbidden {
			t.Fatalf("readOnly=%v denied: %s", readOnly, rec.Body.String())
		}
	}
}
