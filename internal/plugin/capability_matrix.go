package plugin

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Capability ids in the one stable order the matrix is always answered in.
const (
	CapServersCreateDelete   = "servers_create_delete"
	CapAccountNetworkPrepare = "account_network_prepare"
	CapSizesPrices           = "sizes_prices"
	CapBillingRead           = "billing_read"
	CapRemoteSetup           = "remote_setup"
	CapObjectStorage         = "object_storage"
)

// CapabilityIDs is the closed, ordered set of capability ids.
var CapabilityIDs = []string{CapServersCreateDelete, CapAccountNetworkPrepare, CapSizesPrices, CapBillingRead, CapRemoteSetup, CapObjectStorage}

// Capability states. Unknown means "not checked", the default when a plugin declares nothing.
const (
	CapEnabled = "enabled"
	CapPartial = "partial"
	CapOff     = "off"
	CapUnknown = "unknown"
)

// ProbeCheckPrefix marks readiness checks that only feed the matrix. They are not listed as account checks.
const ProbeCheckPrefix = "probe_"

const (
	maxCapNeeds    = 8
	maxCapUnlocked = 4
	maxCapChecks   = 12
	maxDisplayName = 40
)

var (
	capTokenPattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9:_.*-]{0,59}$`)
	longDigitRun    = regexp.MustCompile(`[0-9]{8,}`)
)

// CapabilityDecl is a manifest declaration: which probe checks decide one capability and what grants it.
type CapabilityDecl struct {
	ID         string   `yaml:"id" json:"id"`
	Needs      []string `yaml:"needs" json:"needs,omitempty"`
	UnlockedBy []string `yaml:"unlocked_by" json:"unlocked_by,omitempty"`
	Checks     []string `yaml:"checks" json:"checks,omitempty"`
}

// Capability is one row of the matrix an account answers with.
type Capability struct {
	ID         string   `json:"id"`
	LabelKey   string   `json:"label_key"`
	State      string   `json:"state"`
	Needs      []string `json:"needs"`
	UnlockedBy []string `json:"unlocked_by"`
}

func validateDisplayName(n string) error {
	// ref: d48eea1eb929
	if n == "" {
		return nil
	}
	if utf8.RuneCountInString(n) > maxDisplayName || strings.TrimSpace(n) != n {
		return invalid("display_name is 40 printable characters at most, without edge spaces")
	}
	for _, r := range n {
		if !unicode.IsPrint(r) {
			return invalid("display_name must be printable text")
		}
	}
	return nil
}

func (b ReadinessBlock) validateCapabilities() error {
	seen := map[string]bool{}
	for _, c := range b.Capabilities {
		if !slices.Contains(CapabilityIDs, c.ID) || seen[c.ID] {
			return invalid("readiness capability %q is unknown or repeated", c.ID)
		}
		seen[c.ID] = true
		if len(c.Needs) > maxCapNeeds || len(c.UnlockedBy) > maxCapUnlocked || len(c.Checks) > maxCapChecks {
			return invalid("readiness capability %s has too many needs, unlocked_by or checks", c.ID)
		}
		for _, t := range slices.Concat(c.Needs, c.UnlockedBy) {
			if !capTokenPattern.MatchString(t) || longDigitRun.MatchString(t) {
				return invalid("readiness capability %s has a malformed permission name", c.ID)
			}
		}
		for _, id := range c.Checks {
			if !readinessIDPattern.MatchString(id) {
				return invalid("readiness capability %s names a malformed check id", c.ID)
			}
		}
	}
	return nil
}

// VisibleChecks drops the probe checks, which only feed the capability matrix.
func VisibleChecks(checks []ReadinessCheck) []ReadinessCheck {
	out := make([]ReadinessCheck, 0, len(checks))
	for _, c := range checks {
		if !strings.HasPrefix(c.ID, ProbeCheckPrefix) {
			out = append(out, c)
		}
	}
	return out
}

// BuildCapabilityMatrix answers all six ids in fixed order. A capability the manifest does not
// declare, or whose probe checks were not reported, is unknown (not checked), never enabled.
func BuildCapabilityMatrix(man Manifest, checks []ReadinessCheck) []Capability {
	byID := make(map[string]string, len(checks))
	for _, c := range checks {
		byID[c.ID] = c.State
	}
	decl := make(map[string]CapabilityDecl, len(man.Readiness.Capabilities))
	for _, d := range man.Readiness.Capabilities {
		decl[d.ID] = d
	}
	out := make([]Capability, 0, len(CapabilityIDs))
	for _, id := range CapabilityIDs {
		d := decl[id]
		state := capabilityState(d.Checks, byID)
		unlocked := []string{}
		if state != CapEnabled {
			unlocked = maskTokens(d.UnlockedBy)
		}
		out = append(out, Capability{ID: id, LabelKey: "cloud.capability." + id, State: state, Needs: maskTokens(d.Needs), UnlockedBy: unlocked})
	}
	return out
}

// capabilityState is enabled only when every probe passed. A mix of passed and failed or unchecked is partial.
func capabilityState(ids []string, byID map[string]string) string {
	pass, fail, unchecked := 0, 0, 0
	for _, id := range ids {
		switch byID[id] {
		case ReadinessOK:
			pass++
		case ReadinessBlocked, ReadinessMissing:
			fail++
		default:
			unchecked++
		}
	}
	switch {
	case pass == 0 && fail == 0:
		return CapUnknown
	case fail == 0 && unchecked == 0:
		return CapEnabled
	case pass == 0:
		return CapOff
	}
	return CapPartial
}

// maskTokens hides any long digit run, so an account id can never ride along in a permission name.
func maskTokens(in []string) []string {
	out := make([]string, 0, len(in))
	for _, t := range in {
		out = append(out, longDigitRun.ReplaceAllString(t, "****"))
	}
	return out
}
