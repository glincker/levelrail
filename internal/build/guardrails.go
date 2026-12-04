package build

import (
	"fmt"
	"time"
)

// Tier is a capacity class of a build node.
type Tier string

// Tiers; unknown means the host size could not be read.
const (
	TierSmall     Tier = "small"
	TierMedium    Tier = "medium"
	TierLarge     Tier = "large"
	TierDedicated Tier = "dedicated"
	TierUnknown   Tier = "unknown"
)

// Level says how far limits sit from what a node can take. It is computed, never stored.
type Level string

// Levels in rising order.
const (
	LevelSafe   Level = "safe"
	LevelCustom Level = "custom"
	LevelDanger Level = "danger"
)

// Fields a finding can point at.
const (
	FieldConcurrency  = "max_concurrent"
	FieldTimeout      = "timeout_seconds"
	FieldMemory       = "memory_mb"
	FieldCPU          = "cpu_millis"
	FieldMaxWait      = "max_wait_seconds"
	FieldPressureShed = "pressure_shed"
)

const (
	smallCPUMillis      = 1000
	sharedCPUPercent    = 75
	dedicatedCPUPercent = 90
	mediumSlotMax       = 2
	timeoutHeadroom     = 2
)

// GuardrailConfig holds the tunables of the capacity math; every value comes from runtime settings.
type GuardrailConfig struct {
	ReserveFloorMB, ReservePercent, MinBuildMB, CPUsPerSlot int
	SlotMaxLarge, SlotMaxDedicated, HardReserveMB           int
	SmallCPUs, SmallMB, LargeCPUs, LargeMB                  int
	HardTimeout                                             time.Duration
	TimeoutSmall, TimeoutMedium                             time.Duration
	TimeoutLarge, TimeoutDedicated                          time.Duration
}

// NodeCapacity is what is known about a build node; zero CPUs or RAM means unknown.
type NodeCapacity struct {
	CPUs, RAMMB    int
	AppsMB         int
	ControlPlaneMB int
	Dedicated      bool
}

// Profile is the safe envelope and hard ceilings of one node. Zero ceilings mean unknown.
type Profile struct {
	Capacity  NodeCapacity
	Tier      Tier
	Known     bool
	ReserveMB int
	PoolMB    int
	// Exhausted means the pool is too small for even one build of the minimum size.
	Exhausted         bool
	Slots             int
	PerBuildMB        int
	PerBuildCPUMillis int
	Timeout           time.Duration
	MaxTimeout        time.Duration
	CeilingSlots      int
	CeilingMemoryMB   int
	CeilingTimeout    time.Duration
}

func tierOf(n NodeCapacity, c GuardrailConfig) Tier {
	// ref: 645709e17efd
	switch {
	case n.CPUs <= 0 || n.RAMMB <= 0:
		return TierUnknown
	case n.Dedicated:
		return TierDedicated
	case n.CPUs <= c.SmallCPUs || n.RAMMB < c.SmallMB:
		return TierSmall
	case n.CPUs >= c.LargeCPUs && n.RAMMB >= c.LargeMB:
		return TierLarge
	}
	return TierMedium
}

// ProfileNode derives the safe envelope and hard ceilings of a node.
func ProfileNode(n NodeCapacity, c GuardrailConfig) Profile {
	p := Profile{Capacity: n, Tier: tierOf(n, c), CeilingTimeout: c.HardTimeout, Slots: 1}
	slotMax := 1
	switch p.Tier {
	case TierMedium:
		p.Timeout, slotMax = c.TimeoutMedium, mediumSlotMax
	case TierLarge:
		p.Timeout, slotMax = c.TimeoutLarge, c.SlotMaxLarge
	case TierDedicated:
		p.Timeout, slotMax = c.TimeoutDedicated, c.SlotMaxDedicated
	default:
		p.Timeout = c.TimeoutSmall
	}
	p.MaxTimeout = p.Timeout * timeoutHeadroom
	if p.CeilingTimeout > 0 {
		p.MaxTimeout = min(p.MaxTimeout, p.CeilingTimeout)
	}
	if p.Tier == TierUnknown {
		return p
	}
	p.Known = true
	p.ReserveMB = max(c.ReserveFloorMB, n.RAMMB*c.ReservePercent/100)
	if !n.Dedicated {
		p.ReserveMB += n.AppsMB
	}
	p.PoolMB = max(n.RAMMB-p.ReserveMB, 0)
	p.Exhausted = p.PoolMB < c.MinBuildMB
	p.Slots = max(min(n.CPUs/max(c.CPUsPerSlot, 1), p.PoolMB/max(c.MinBuildMB, 1), slotMax), 1)
	p.PerBuildMB = p.PoolMB / p.Slots
	switch p.Tier {
	case TierSmall:
		p.PerBuildCPUMillis = smallCPUMillis
	case TierDedicated:
		p.PerBuildCPUMillis = n.CPUs * 1000 * dedicatedCPUPercent / 100 / p.Slots
	default:
		p.PerBuildCPUMillis = n.CPUs * 1000 * sharedCPUPercent / 100 / p.Slots
	}
	p.CeilingSlots = n.CPUs
	p.CeilingMemoryMB = max(n.RAMMB-c.HardReserveMB-n.ControlPlaneMB, 0)
	return p
}

// GuardrailInput is the limits in effect on a node and which of them a user set.
type GuardrailInput struct {
	Limits  Limits
	MaxWait time.Duration
	// CheckHost adds the host pressure checks, which only apply to the control plane host.
	CheckHost    bool
	PressureShed bool
	UserSet      map[string]bool
}

// Finding explains why one field is not at a safe default.
type Finding struct {
	Field       string
	Level       Level
	PastCeiling bool
	Message     string
}

// Classification is the worst level over all fields plus the reasons.
type Classification struct {
	Level    Level
	Findings []Finding
}

func levelRank(l Level) int {
	switch l {
	case LevelDanger:
		return 2
	case LevelCustom:
		return 1
	}
	return 0
}

// WorstLevel returns the more severe of two levels.
func WorstLevel(a, b Level) Level {
	if levelRank(b) > levelRank(a) {
		return b
	}
	return a
}

type classifier struct {
	out  Classification
	user map[string]bool
}

func (c *classifier) add(field string, level Level, past bool, msg string, args ...any) {
	c.out.Level = WorstLevel(c.out.Level, level)
	c.out.Findings = append(c.out.Findings, Finding{Field: field, Level: level, PastCeiling: past, Message: fmt.Sprintf(msg, args...)})
}

func (c *classifier) within(field string) {
	if c.user[field] {
		c.add(field, LevelCustom, false, "changed from the default and inside what this server can take")
	}
}

// ClassifyLimits judges the limits in effect against a node's profile.
func ClassifyLimits(p Profile, in GuardrailInput) Classification {
	c := &classifier{out: Classification{Level: LevelSafe}, user: in.UserSet}
	classifyConcurrency(c, p, in.Limits)
	classifyMemory(c, p, in.Limits)
	classifyCPU(c, p, in.Limits)
	classifyTimeout(c, p, in.Limits)
	if in.MaxWait <= 0 {
		c.add(FieldMaxWait, LevelDanger, true, "builds may wait to start without limit")
	}
	if in.CheckHost && !in.PressureShed {
		c.add(FieldPressureShed, LevelDanger, false, "new builds are not held while this server is under critical pressure")
	}
	return c.out
}

func classifyConcurrency(c *classifier, p Profile, l Limits) {
	n := l.MaxConcurrent
	switch {
	case n <= 0:
		c.add(FieldConcurrency, LevelDanger, true, "any number of builds may run at once")
	case p.Known && n > p.CeilingSlots:
		c.add(FieldConcurrency, LevelDanger, true, "%d builds at once is more than the %d CPUs", n, p.CeilingSlots)
	case p.Known && n > p.Slots:
		c.add(FieldConcurrency, LevelDanger, false, "%d builds at once is more than the %d this server can take", n, p.Slots)
	default:
		c.within(FieldConcurrency)
	}
}

func runningBuilds(p Profile, l Limits) int {
	if l.MaxConcurrent <= 0 {
		return max(p.CeilingSlots, 1)
	}
	return l.MaxConcurrent
}

func unlimitedLevel(p Profile) Level {
	if p.Tier == TierDedicated {
		return LevelCustom
	}
	return LevelDanger
}

func classifyMemory(c *classifier, p Profile, l Limits) {
	total := l.MemoryMB * runningBuilds(p, l)
	switch {
	case l.MemoryMB <= 0:
		c.add(FieldMemory, unlimitedLevel(p), false, "build memory has no limit")
	case p.Known && total > p.CeilingMemoryMB:
		c.add(FieldMemory, LevelDanger, true, "builds may use %d MiB together, past the %d MiB this server can ever give them", total, p.CeilingMemoryMB)
	case p.Known && total > p.PoolMB:
		c.add(FieldMemory, LevelDanger, false, "builds may use %d MiB together but only %d MiB is free of apps and reserve", total, p.PoolMB)
	default:
		c.within(FieldMemory)
	}
}

func classifyCPU(c *classifier, p Profile, l Limits) {
	switch {
	case l.CPUMillis <= 0:
		c.add(FieldCPU, unlimitedLevel(p), false, "build CPU has no limit")
	case p.Known && l.CPUMillis > p.Capacity.CPUs*1000:
		c.add(FieldCPU, LevelDanger, true, "%d millicores is more than the %d CPUs", l.CPUMillis, p.Capacity.CPUs)
	default:
		c.within(FieldCPU)
	}
}

func classifyTimeout(c *classifier, p Profile, l Limits) {
	switch {
	case l.Timeout <= 0:
		c.add(FieldTimeout, LevelDanger, true, "builds never time out")
	case p.CeilingTimeout > 0 && l.Timeout > p.CeilingTimeout:
		c.add(FieldTimeout, LevelDanger, true, "timeout %s is past the %s ceiling", l.Timeout, p.CeilingTimeout)
	case l.Timeout > p.MaxTimeout:
		c.add(FieldTimeout, LevelDanger, false, "timeout %s is past %s, twice the default for this server", l.Timeout, p.MaxTimeout)
	default:
		c.within(FieldTimeout)
	}
}
