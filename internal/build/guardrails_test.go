package build

import (
	"testing"
	"time"
)

func testGuardrailConfig() GuardrailConfig {
	return GuardrailConfig{
		ReserveFloorMB: 768, ReservePercent: 20, MinBuildMB: 1024, CPUsPerSlot: 2,
		SlotMaxLarge: 4, SlotMaxDedicated: 8, HardReserveMB: 512, HardTimeout: 24 * time.Hour,
		SmallCPUs: 2, SmallMB: 4096, LargeCPUs: 8, LargeMB: 16384,
		TimeoutSmall: 20 * time.Minute, TimeoutMedium: 30 * time.Minute, TimeoutLarge: 45 * time.Minute, TimeoutDedicated: time.Hour,
	}
}

func TestProfileNode(t *testing.T) {
	cases := []struct {
		name              string
		in                NodeCapacity
		tier              Tier
		slots, pool, per  int
		cpu               int
		timeout           time.Duration
		exhausted, noSize bool
	}{
		{name: "small", in: NodeCapacity{CPUs: 2, RAMMB: 4096, AppsMB: 1024}, tier: TierSmall, slots: 1, pool: 2253, per: 2253, cpu: 1000, timeout: 20 * time.Minute},
		{name: "small full", in: NodeCapacity{CPUs: 1, RAMMB: 2048, AppsMB: 1024}, tier: TierSmall, slots: 1, pool: 256, per: 256, cpu: 1000, timeout: 20 * time.Minute, exhausted: true},
		{name: "medium", in: NodeCapacity{CPUs: 4, RAMMB: 8192}, tier: TierMedium, slots: 2, pool: 6554, per: 3277, cpu: 1500, timeout: 30 * time.Minute},
		{name: "large", in: NodeCapacity{CPUs: 32, RAMMB: 65536}, tier: TierLarge, slots: 4, pool: 52429, per: 13107, cpu: 6000, timeout: 45 * time.Minute},
		{name: "dedicated ignores apps", in: NodeCapacity{CPUs: 32, RAMMB: 65536, AppsMB: 9999, Dedicated: true}, tier: TierDedicated, slots: 8, pool: 52429, per: 6553, cpu: 3600, timeout: time.Hour},
		{name: "unknown", in: NodeCapacity{}, tier: TierUnknown, slots: 1, timeout: 20 * time.Minute, noSize: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := ProfileNode(c.in, testGuardrailConfig())
			if p.Tier != c.tier || p.Slots != c.slots || p.PoolMB != c.pool || p.PerBuildMB != c.per || p.PerBuildCPUMillis != c.cpu || p.Timeout != c.timeout {
				t.Fatalf("profile = %+v", p)
			}
			if p.Exhausted != c.exhausted || p.Known == c.noSize {
				t.Fatalf("flags = %+v", p)
			}
		})
	}
}

func TestClassifyLimits(t *testing.T) {
	cfg := testGuardrailConfig()
	small := ProfileNode(NodeCapacity{CPUs: 2, RAMMB: 4096, AppsMB: 1024, ControlPlaneMB: 100}, cfg)
	base := GuardrailInput{Limits: Limits{MaxConcurrent: 1, Timeout: 20 * time.Minute, MemoryMB: 2048, CPUMillis: 1000}, MaxWait: time.Hour, CheckHost: true, PressureShed: true}
	cases := []struct {
		name  string
		edit  func(*GuardrailInput)
		level Level
		field string
		past  bool
	}{
		{name: "defaults", edit: func(*GuardrailInput) {}, level: LevelSafe},
		{name: "user set inside", edit: func(in *GuardrailInput) { in.UserSet = map[string]bool{FieldTimeout: true} }, level: LevelCustom, field: FieldTimeout},
		{name: "memory unlimited", edit: func(in *GuardrailInput) { in.Limits.MemoryMB = 0 }, level: LevelDanger, field: FieldMemory},
		{name: "memory over pool", edit: func(in *GuardrailInput) { in.Limits.MemoryMB = 3000 }, level: LevelDanger, field: FieldMemory},
		{name: "memory past ceiling", edit: func(in *GuardrailInput) { in.Limits.MemoryMB = 4000 }, level: LevelDanger, field: FieldMemory, past: true},
		{name: "cpu unlimited", edit: func(in *GuardrailInput) { in.Limits.CPUMillis = 0 }, level: LevelDanger, field: FieldCPU},
		{name: "cpu past cores", edit: func(in *GuardrailInput) { in.Limits.CPUMillis = 2001 }, level: LevelDanger, field: FieldCPU, past: true},
		{name: "slots over derived", edit: func(in *GuardrailInput) { in.Limits.MaxConcurrent = 2; in.Limits.MemoryMB = 1000 }, level: LevelDanger, field: FieldConcurrency},
		{name: "slots past cpus", edit: func(in *GuardrailInput) { in.Limits.MaxConcurrent = 3; in.Limits.MemoryMB = 500 }, level: LevelDanger, field: FieldConcurrency, past: true},
		{name: "timeout over double", edit: func(in *GuardrailInput) { in.Limits.Timeout = 41 * time.Minute }, level: LevelDanger, field: FieldTimeout},
		{name: "timeout past ceiling", edit: func(in *GuardrailInput) { in.Limits.Timeout = 25 * time.Hour }, level: LevelDanger, field: FieldTimeout, past: true},
		{name: "no timeout", edit: func(in *GuardrailInput) { in.Limits.Timeout = 0 }, level: LevelDanger, field: FieldTimeout, past: true},
		{name: "unbounded wait", edit: func(in *GuardrailInput) { in.MaxWait = 0 }, level: LevelDanger, field: FieldMaxWait, past: true},
		{name: "shed off", edit: func(in *GuardrailInput) { in.PressureShed = false }, level: LevelDanger, field: FieldPressureShed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			c.edit(&in)
			got := ClassifyLimits(small, in)
			if got.Level != c.level {
				t.Fatalf("level = %s, findings %+v", got.Level, got.Findings)
			}
			if c.field == "" {
				return
			}
			for _, f := range got.Findings {
				if f.Field == c.field && f.Level == c.level && f.PastCeiling == c.past {
					return
				}
			}
			t.Fatalf("no %s finding (past=%v) in %+v", c.field, c.past, got.Findings)
		})
	}
}

func TestClassifyUnknownAndDedicated(t *testing.T) {
	cfg := testGuardrailConfig()
	l := Limits{MaxConcurrent: 1, Timeout: 20 * time.Minute, MemoryMB: 8000, CPUMillis: 8000}
	if got := ClassifyLimits(ProfileNode(NodeCapacity{}, cfg), GuardrailInput{Limits: l, MaxWait: time.Hour}); got.Level != LevelSafe {
		t.Fatalf("unknown host must not judge sizes: %+v", got)
	}
	ded := ProfileNode(NodeCapacity{CPUs: 16, RAMMB: 32768, Dedicated: true}, cfg)
	l = Limits{MaxConcurrent: 8, Timeout: time.Hour}
	if got := ClassifyLimits(ded, GuardrailInput{Limits: l, MaxWait: time.Hour}); got.Level != LevelCustom {
		t.Fatalf("unlimited on a dedicated builder is custom: %+v", got)
	}
}
