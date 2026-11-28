// Package buildrunners decides when elastic build runners should be created or
// destroyed. It is pure: callers gather the facts and act on the plan.
package buildrunners

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Demand kinds.
const (
	KindPlatform = "platform"
	KindCapacity = "capacity"
)

// Stable refusal codes, safe to match on in the API, audit rows and the dashboard.
const (
	CodeNoAccount      = "no_account"
	CodeNoRegion       = "no_region_allowed"
	CodeNoSize         = "no_size_for_arch"
	CodeBudgetZero     = "budget_zero"
	CodeMaxRunners     = "max_runners"
	CodePriceUnknown   = "price_unknown"
	CodeBudgetExceeded = "budget_exceeded"
	CodeUnknownArch    = "unknown_arch"
)

// Demand is one build that could not be placed well on the runners that exist.
type Demand struct {
	App  string `json:"app"`
	Arch string `json:"arch"`
	Kind string `json:"kind"`
}

// Runner is one build runner as the planner sees it.
type Runner struct {
	ID           string `json:"id"`
	Arch         string `json:"arch"`
	Elastic      bool   `json:"elastic"`
	Cordoned     bool   `json:"cordoned"`
	ActiveBuilds int    `json:"active_builds"`
	// IdleSince is the last build end, or the enroll time when it never built.
	IdleSince  time.Time `json:"idle_since"`
	MonthlyUSD float64   `json:"monthly_usd"`
}

// Caps are every limit the planner obeys. Zero values refuse, so a caller that
// forgets a field creates nothing.
type Caps struct {
	AccountID      string
	MaxRunners     int
	MaxMonthlyUSD  float64
	IdleTTL        time.Duration
	AllowedRegions []string
	// SizeByArch maps an arch such as linux/arm64 to the one size used for it.
	SizeByArch map[string]string
	// PriceBySize is the listed monthly price per size; a missing size is refused.
	PriceBySize map[string]float64
	// SpentMonthUSD is what live and past elastic runners already cost this month.
	SpentMonthUSD float64
}

// Provision asks for one new runner.
type Provision struct {
	Arch       string   `json:"arch"`
	Size       string   `json:"size"`
	Region     string   `json:"region"`
	AccountID  string   `json:"account_id"`
	Kind       string   `json:"kind"`
	Apps       []string `json:"apps"`
	MonthlyUSD float64  `json:"monthly_usd"`
}

// Destroy asks for one idle elastic runner to be removed.
type Destroy struct {
	RunnerID    string `json:"runner_id"`
	Arch        string `json:"arch"`
	IdleSeconds int64  `json:"idle_seconds"`
	Reason      string `json:"reason"`
}

// Refusal says why a demand got no runner.
type Refusal struct {
	Arch   string `json:"arch"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// Plan is the full outcome of one Decide call.
type Plan struct {
	Provisions []Provision `json:"provisions"`
	Destroys   []Destroy   `json:"destroys"`
	Refusals   []Refusal   `json:"refusals"`
}

type demandGroup struct {
	kind string
	apps map[string]bool
}

// Decide plans creates and destroys from the facts given. It reads no clock and does no I/O.
func Decide(demands []Demand, runners []Runner, caps Caps, now time.Time) Plan {
	plan := Plan{Provisions: []Provision{}, Destroys: []Destroy{}, Refusals: []Refusal{}}
	destroying := planDestroys(&plan, runners, caps.IdleTTL, now)

	live := 0
	covered := map[string]bool{}
	for _, r := range runners {
		if !r.Elastic {
			continue
		}
		// A runner still counts toward the cap until its destroy is confirmed and the row is gone.
		live++
		if !destroying[r.ID] && !r.Cordoned {
			covered[r.Arch] = true
		}
	}

	groups := map[string]*demandGroup{}
	for _, d := range demands {
		arch := strings.TrimSpace(d.Arch)
		if arch == "" {
			plan.Refusals = append(plan.Refusals, Refusal{Code: CodeUnknownArch, Reason: "a build demand named no architecture"})
			continue
		}
		g := groups[arch]
		if g == nil {
			g = &demandGroup{kind: d.Kind, apps: map[string]bool{}}
			groups[arch] = g
		}
		// A missing platform is the stronger signal than queue pressure.
		if d.Kind == KindPlatform {
			g.kind = KindPlatform
		}
		if d.App != "" {
			g.apps[d.App] = true
		}
	}
	archs := make([]string, 0, len(groups))
	for a := range groups {
		archs = append(archs, a)
	}
	sort.Strings(archs)

	spent := caps.SpentMonthUSD
	for _, arch := range archs {
		if covered[arch] {
			continue
		}
		size := caps.SizeByArch[arch]
		code, reason := refuseCreate(caps, arch, size, live)
		price := caps.PriceBySize[size]
		if code == "" {
			if _, ok := caps.PriceBySize[size]; !ok || price < 0 {
				code, reason = CodePriceUnknown, "no listed price for size "+size
			} else if spent+price > caps.MaxMonthlyUSD {
				code, reason = CodeBudgetExceeded, fmt.Sprintf("%s would pass the monthly budget of %.2f USD", size, caps.MaxMonthlyUSD)
			}
		}
		if code != "" {
			plan.Refusals = append(plan.Refusals, Refusal{Arch: arch, Code: code, Reason: reason})
			continue
		}
		g := groups[arch]
		apps := make([]string, 0, len(g.apps))
		for a := range g.apps {
			apps = append(apps, a)
		}
		sort.Strings(apps)
		plan.Provisions = append(plan.Provisions, Provision{
			Arch: arch, Size: size, Region: caps.AllowedRegions[0], AccountID: caps.AccountID,
			Kind: g.kind, Apps: apps, MonthlyUSD: price,
		})
		live++
		spent += price
	}
	return plan
}

// planDestroys adds idle elastic runners to the plan and returns their ids.
// A zero TTL never destroys; the setting enforces a floor so that stays a test-only state.
func planDestroys(plan *Plan, runners []Runner, ttl time.Duration, now time.Time) map[string]bool {
	destroying := map[string]bool{}
	if ttl <= 0 {
		return destroying
	}
	for _, r := range runners {
		if !r.Elastic || r.Cordoned || r.ActiveBuilds > 0 || r.IdleSince.IsZero() {
			continue
		}
		idle := now.Sub(r.IdleSince)
		if idle < ttl {
			continue
		}
		destroying[r.ID] = true
		plan.Destroys = append(plan.Destroys, Destroy{
			RunnerID: r.ID, Arch: r.Arch, IdleSeconds: int64(idle.Seconds()),
			Reason: fmt.Sprintf("idle for %s, past the %s limit", idle.Round(time.Second), ttl),
		})
	}
	sort.Slice(plan.Destroys, func(i, j int) bool { return plan.Destroys[i].RunnerID < plan.Destroys[j].RunnerID })
	return destroying
}

// refuseCreate returns the first cap that blocks a create, in a fixed order so codes stay stable.
func refuseCreate(caps Caps, arch, size string, live int) (code, reason string) {
	switch {
	case caps.AccountID == "":
		return CodeNoAccount, "no cloud account is set for elastic runners"
	case len(caps.AllowedRegions) == 0:
		return CodeNoRegion, "no region is allowed for elastic runners"
	case size == "":
		return CodeNoSize, "no size is allowed for " + arch
	case caps.MaxMonthlyUSD <= 0:
		return CodeBudgetZero, "the monthly runner budget is 0"
	case caps.MaxRunners <= 0 || live >= caps.MaxRunners:
		return CodeMaxRunners, fmt.Sprintf("the limit of %d elastic runners is reached", caps.MaxRunners)
	}
	return "", ""
}

// ParseSizeMap reads "os/arch=size" entries into a map; a bad entry is an error.
func ParseSizeMap(items []string) (map[string]string, error) {
	out := make(map[string]string, len(items))
	for _, it := range items {
		arch, size, ok := strings.Cut(strings.TrimSpace(it), "=")
		arch, size = strings.TrimSpace(arch), strings.TrimSpace(size)
		if !ok || size == "" || !strings.Contains(arch, "/") || strings.HasPrefix(arch, "/") || strings.HasSuffix(arch, "/") {
			return nil, fmt.Errorf("%q must look like linux/arm64=size", it)
		}
		out[arch] = size
	}
	return out, nil
}
