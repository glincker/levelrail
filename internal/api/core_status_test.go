package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/core"
)

func TestApplyCoreStatus(t *testing.T) {
	cases := []struct {
		name  string
		st    core.State
		multi bool
		want  string
		err   string
	}{
		{"absent", core.StateAbsent, false, engineBuiltin, ""},
		{"ready", core.StateReady, true, engineActive, ""},
		{"restart single", core.StateRestarting, false, engineBuiltin, "unavailable"},
		{"restart multi", core.StateRestarting, true, engineFrozen, "unavailable"},
		{"unverified", core.StateUnverified, false, engineUnverified, "verification"},
		{"incompatible", core.StateIncompatible, false, engineIncompatible, "incompatible"},
	}
	for _, c := range cases {
		res := coreStatusResource{Engine: engineBuiltin, MultiNode: c.multi}
		applyCoreStatus(&res, core.ModeAuto, core.Status{State: c.st, EngineVersion: "1.2.3"})
		if res.Engine != c.want || res.LastError != c.err {
			t.Errorf("%s: got %s/%s", c.name, res.Engine, res.LastError)
		}
	}
}
