package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/supplychain"
)

type fakeScannerCfg struct {
	SupplyChainService
	cfg supplychain.Config
}

func (f fakeScannerCfg) Config() supplychain.Config { return f.cfg }

func TestDoctorCheckScannerImage(t *testing.T) {
	run := func(cfg supplychain.Config) doctorCheckResource {
		return (&Router{supplyChain: fakeScannerCfg{cfg: cfg}}).doctorCheckScannerImage(context.Background())
	}
	if got := run(supplychain.Config{Enabled: true, Image: "registry.example/scan:1"}); got.Status != doctorStatusWarn {
		t.Errorf("tag only: %v", got.Status)
	}
	if got := run(supplychain.Config{Enabled: true, Image: supplychain.DefaultTrivyImage}); got.Status != doctorStatusOK {
		t.Errorf("pinned: %v", got.Status)
	}
	if got := run(supplychain.Config{Enabled: false, Image: "x:1"}); got.Status != doctorStatusOK {
		t.Errorf("disabled: %v", got.Status)
	}
	if got := (&Router{}).doctorCheckScannerImage(context.Background()); got.Status != doctorStatusUnknown {
		t.Errorf("none: %v", got.Status)
	}
}
