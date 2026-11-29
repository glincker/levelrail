package buildrunners

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func okCaps() Caps {
	return Caps{
		AccountID: "acct", MaxRunners: 2, MaxMonthlyUSD: 100, IdleTTL: 15 * time.Minute,
		AllowedRegions: []string{"r1", "r2"},
		SizeByArch:     map[string]string{"linux/arm64": "small", "linux/amd64": "med"},
		PriceBySize:    map[string]float64{"small": 10, "med": 30},
	}
}

func TestDecideProvisionAndDedupe(t *testing.T) {
	d := []Demand{{App: "b", Arch: "linux/arm64", Kind: KindCapacity}, {App: "a", Arch: "linux/arm64", Kind: KindPlatform}}
	p := Decide(d, nil, okCaps(), t0)
	if len(p.Provisions) != 1 || len(p.Refusals) != 0 {
		t.Fatalf("plan %+v", p)
	}
	got := p.Provisions[0]
	if got.Kind != KindPlatform || got.Region != "r1" || got.Size != "small" || len(got.Apps) != 2 || got.Apps[0] != "a" {
		t.Fatalf("provision %+v", got)
	}
}

func TestDecideFailClosed(t *testing.T) {
	d := []Demand{{App: "a", Arch: "linux/arm64", Kind: KindPlatform}}
	cases := map[string]func(*Caps){
		CodeNoAccount:      func(c *Caps) { c.AccountID = "" },
		CodeNoRegion:       func(c *Caps) { c.AllowedRegions = nil },
		CodeNoSize:         func(c *Caps) { c.SizeByArch = nil },
		CodeBudgetZero:     func(c *Caps) { c.MaxMonthlyUSD = 0 },
		CodeMaxRunners:     func(c *Caps) { c.MaxRunners = 0 },
		CodePriceUnknown:   func(c *Caps) { c.PriceBySize = nil },
		CodeBudgetExceeded: func(c *Caps) { c.SpentMonthUSD = 95 },
	}
	for code, mut := range cases {
		c := okCaps()
		mut(&c)
		p := Decide(d, nil, c, t0)
		if len(p.Provisions) != 0 || len(p.Refusals) != 1 || p.Refusals[0].Code != code || p.Refusals[0].Reason == "" {
			t.Errorf("%s: plan %+v", code, p)
		}
	}
	if p := Decide([]Demand{{App: "a", Kind: KindCapacity}}, nil, okCaps(), t0); len(p.Refusals) != 1 || p.Refusals[0].Code != CodeUnknownArch {
		t.Errorf("unknown arch: %+v", p)
	}
}

func TestDecideMaxRunnersCountsPlanned(t *testing.T) {
	c := okCaps()
	c.MaxRunners = 1
	d := []Demand{{App: "a", Arch: "linux/arm64"}, {App: "b", Arch: "linux/amd64"}}
	p := Decide(d, nil, c, t0)
	if len(p.Provisions) != 1 || len(p.Refusals) != 1 || p.Refusals[0].Code != CodeMaxRunners {
		t.Fatalf("plan %+v", p)
	}
}

func TestDecideExistingRunnerCoversArch(t *testing.T) {
	r := []Runner{{ID: "n1", Arch: "linux/arm64", Elastic: true, ActiveBuilds: 1, IdleSince: t0}}
	p := Decide([]Demand{{App: "a", Arch: "linux/arm64"}}, r, okCaps(), t0)
	if len(p.Provisions) != 0 || len(p.Refusals) != 0 {
		t.Fatalf("plan %+v", p)
	}
}

func TestDecideIdleTTLDestroys(t *testing.T) {
	old := t0.Add(-20 * time.Minute)
	r := []Runner{
		{ID: "idle", Arch: "linux/arm64", Elastic: true, IdleSince: old},
		{ID: "fresh", Arch: "linux/arm64", Elastic: true, IdleSince: t0.Add(-time.Minute)},
		{ID: "busy", Arch: "linux/arm64", Elastic: true, ActiveBuilds: 1, IdleSince: old},
		{ID: "cordoned", Arch: "linux/arm64", Elastic: true, Cordoned: true, IdleSince: old},
		{ID: "manual", Arch: "linux/arm64", Elastic: false, IdleSince: old},
	}
	p := Decide(nil, r, okCaps(), t0)
	if len(p.Destroys) != 1 || p.Destroys[0].RunnerID != "idle" {
		t.Fatalf("destroys %+v", p.Destroys)
	}
	c := okCaps()
	c.IdleTTL = 0
	if p := Decide(nil, r, c, t0); len(p.Destroys) != 0 {
		t.Fatalf("ttl 0 must not destroy: %+v", p.Destroys)
	}
}

func TestDecideDestroyingRunnerHoldsSlotUntilConfirmed(t *testing.T) {
	c := okCaps()
	c.MaxRunners = 1
	r := []Runner{{ID: "idle", Arch: "linux/arm64", Elastic: true, IdleSince: t0.Add(-time.Hour)}}
	p := Decide([]Demand{{App: "a", Arch: "linux/arm64"}}, r, c, t0)
	if len(p.Destroys) != 1 || len(p.Provisions) != 0 || len(p.Refusals) != 1 || p.Refusals[0].Code != CodeMaxRunners {
		t.Fatalf("plan %+v", p)
	}
}

func TestParseSizeMap(t *testing.T) {
	m, err := ParseSizeMap([]string{"linux/arm64=VM.A1", " linux/amd64 = s-2 "})
	if err != nil || m["linux/arm64"] != "VM.A1" || m["linux/amd64"] != "s-2" {
		t.Fatalf("%v %v", m, err)
	}
	for _, bad := range []string{"arm64=x", "linux/arm64", "linux/arm64=", "/arm64=x"} {
		if _, err := ParseSizeMap([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
