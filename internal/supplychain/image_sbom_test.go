package supplychain

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// scriptRunner answers the SBOM generation run, then the scan run.
type scriptRunner struct {
	*fakeRunner
	outputs [][]byte
}

func (r *scriptRunner) RunOneShot(ctx context.Context, spec docker.OneShotSpec) (docker.OneShotResult, error) {
	res, err := r.fakeRunner.RunOneShot(ctx, spec)
	if n := len(r.specs) - 1; n < len(r.outputs) {
		res.Stdout = r.outputs[n]
	}
	return res, err
}

func imageHarness(t *testing.T, enable bool) (*harness, *scriptRunner) {
	t.Helper()
	h := newHarness(t, nil)
	run := &scriptRunner{fakeRunner: h.runner, outputs: [][]byte{fixture(t, "spdx.json"), fixture(t, "trivy.json")}}
	h.svc.deps.Runner = run
	live := liveFor(t, h)
	if enable {
		if _, err := live.Set(context.Background(), runtimesettings.KeyImageSBOMEnabled, json.RawMessage(`true`), "test"); err != nil {
			t.Fatal(err)
		}
	}
	return h, run
}

const imageRef = "ghcr.io/acme/app@sha256:abababababababababababababababababababababababababababababababab"

func TestAfterImage_OffByDefault(t *testing.T) {
	h, _ := imageHarness(t, false)
	h.settings(t, true, "off")
	if err := h.svc.AfterImage(context.Background(), "web", "da_1", imageRef); err != nil {
		t.Fatal(err)
	}
	if len(h.runner.specs) != 0 {
		t.Fatal("no container may run while the setting is off")
	}
}

func TestAfterImage_RecordsAndScansAnImageDeploy(t *testing.T) {
	h, _ := imageHarness(t, true)
	h.attempt("da_1")
	h.settings(t, true, "off")
	if err := h.svc.AfterImage(context.Background(), "web", "da_1", imageRef); err != nil {
		t.Fatal(err)
	}
	rec, err := h.svc.Get(context.Background(), "web", "da_1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Summary.PackageCount != 4 || rec.ScanStatus != ScanOK {
		t.Errorf("record = %+v", rec)
	}
	gen := h.runner.specs[0]
	if gen.Command[len(gen.Command)-1] != imageRef || len(gen.Files) != 0 || gen.MemoryBytes == 0 || gen.NanoCPUs == 0 || gen.MaxOutput != 16<<20 {
		t.Errorf("generator spec = %+v", gen)
	}
}

func TestAfterImage_SkipsWhenScanningOffBusyOrRefUnsafe(t *testing.T) {
	h, _ := imageHarness(t, true)
	ctx := context.Background()
	if err := h.svc.AfterImage(ctx, "web", "da_1", imageRef); err != nil || len(h.runner.specs) != 0 {
		t.Fatalf("app scanning off: err %v specs %d", err, len(h.runner.specs))
	}
	h.settings(t, true, "off")
	for _, bad := range []string{"--help", "a b", "x;rm", ""} {
		if err := h.svc.AfterImage(ctx, "web", "da_1", bad); err != nil || len(h.runner.specs) != 0 {
			t.Fatalf("ref %q ran a container", bad)
		}
	}
	h.svc.SetBusyGate(func(context.Context) bool { return true })
	if err := h.svc.AfterImage(ctx, "web", "da_1", imageRef); err != nil || len(h.runner.specs) != 0 {
		t.Fatalf("busy host ran a container: %v", err)
	}
}

func TestAfterImage_OversizeSBOMFailsOpenOrClosed(t *testing.T) {
	h, run := imageHarness(t, true)
	h.attempt("da_1")
	h.settings(t, true, "block_on_critical")
	live := h.svc.deps.Live.(*runtimesettings.Service)
	if _, err := live.Set(context.Background(), runtimesettings.KeyImageSBOMMaxMB, json.RawMessage(`1`), "test"); err != nil {
		t.Fatal(err)
	}
	run.outputs = [][]byte{[]byte(strings.Repeat("x", 1<<20))}
	if err := h.svc.AfterImage(context.Background(), "web", "da_1", imageRef); err != nil {
		t.Fatalf("fail open must not block: %v", err)
	}
	setClosed(t, live, "closed")
	h.runner.specs = nil
	err := h.svc.AfterImage(context.Background(), "web", "da_1", imageRef)
	var blocked *BlockedError
	if !errors.As(err, &blocked) || blocked.Code != CodeScanUnavailable {
		t.Fatalf("closed gate err = %v", err)
	}
}
