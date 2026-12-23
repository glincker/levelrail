package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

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

func TestApplyCoreStatusOffMode(t *testing.T) {
	res := coreStatusResource{Mode: string(core.ModeAuto), Engine: engineBuiltin}
	applyCoreStatus(&res, core.ModeOff, core.Status{State: core.StateDisabled})
	if res.Mode != "off" || res.Engine != engineBuiltin || res.EngineVersion != "" {
		t.Errorf("got %+v", res)
	}
}

func TestCoreStatusJSONUsage(t *testing.T) {
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		st   core.Status
		want string
	}{
		{"builtin has empty list", core.Status{State: core.StateAbsent}, `"services":[]`},
		{"ready lists counters", core.Status{
			State: core.StateReady, ProtocolMinor: 1, Services: []string{"placement"},
			Usage: map[string]core.ServiceUsage{"placement": {ServedByEngine: 3, FellBack: 1, Refused: 2, LastDecisionAt: at}},
		}, `"services":[{"name":"placement","served_by_engine":3,"fell_back":1,"refused":2,"last_decision_at":"2026-12-09T10:00:00Z"}]`},
		{"verification_failed keeps counters", core.Status{
			State: core.StateUnverified, Services: []string{"placement"},
			Usage: map[string]core.ServiceUsage{"placement": {FellBack: 5}},
		}, `"services":[{"name":"placement","served_by_engine":0,"fell_back":5,"refused":0}]`},
	}
	for _, c := range cases {
		res := coreStatusResource{Engine: engineBuiltin, Services: []coreServiceResource{}}
		applyCoreStatus(&res, core.ModeAuto, c.st)
		b, err := json.Marshal(res)
		if err != nil || !strings.Contains(string(b), c.want) {
			t.Errorf("%s: %s %v", c.name, b, err)
		}
		if c.st.State == core.StateReady && res.ProtocolMinor != 1 {
			t.Errorf("%s: protocol minor %d", c.name, res.ProtocolMinor)
		}
	}
}

func TestCoreLinkResource(t *testing.T) {
	got := linkResource(core.LinkRole().Status())
	if got.Available || got.State != string(core.StateAbsent) || got.MinEngineVersion == "" {
		t.Fatalf("no link role must read as unavailable: %+v", got)
	}
	if got := linkResource(core.LinkRoleStatus{State: core.StateUpdateNeeded, Enabled: true}); got.Available || !got.Enabled {
		t.Fatalf("an old engine must not read as available: %+v", got)
	}
}
