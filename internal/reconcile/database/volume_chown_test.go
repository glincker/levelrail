package database

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

type chownRuntime struct {
	docker.Runtime
	spec    docker.ContainerSpec
	running bool
}

func (c *chownRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	c.spec = spec
	return "helper", nil
}
func (c *chownRuntime) Start(context.Context, string) error        { return nil }
func (c *chownRuntime) Remove(context.Context, string, bool) error { return nil }
func (c *chownRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return []docker.ContainerState{{ID: "helper", Running: c.running}}, nil
}

func TestChownVolume_OneShotHelper(t *testing.T) {
	rt := &chownRuntime{}
	c := &Controller{runtime: rt}
	if err := c.chownVolume(context.Background(), "vol", documentdbUID); err != nil {
		t.Fatalf("chownVolume: %v", err)
	}
	if want := []string{"sh", "-c", chownScript, "sh", certsHelperMountPath, strconv.Itoa(documentdbUID)}; !slices.Equal(rt.spec.Command, want) {
		t.Errorf("command = %v", rt.spec.Command)
	}
	rt.running = true
	WithVolumeChownTimeout(func() time.Duration { return 300 * time.Millisecond })(c)
	if err := c.chownVolume(context.Background(), "vol", documentdbUID); err == nil {
		t.Error("a helper that never exits must fail the reconcile")
	}
}

// The owner already matching must skip the walk and exit at once.
func TestChownScript_SkipsOwnedDir(t *testing.T) {
	if err := exec.Command("stat", "-c", "%u", ".").Run(); err != nil {
		t.Skip("needs GNU or busybox stat")
	}
	dir := t.TempDir()
	if out, err := exec.Command("sh", "-c", chownScript, "sh", dir, strconv.Itoa(os.Getuid())).CombinedOutput(); err != nil { //nolint:gosec // G204: fixed script, temp dir
		t.Fatalf("script: %v: %s", err, out)
	}
}
