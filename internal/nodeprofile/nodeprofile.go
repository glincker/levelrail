// Package nodeprofile copies one server's settings onto others, as a previewed
// list of changes.
package nodeprofile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
)

// Sections a profile can carry.
const (
	SectionLabels      = "labels"
	SectionThresholds  = "thresholds"
	SectionGuardrails  = "guardrails"
	SectionPatchSafety = "patch_safety"
)

// machineLabels describe the hardware or place, so they are never copied.
var machineLabels = map[string]bool{
	"region": true, "zone": true, "provider": true, "cloud": true, "arch": true, "os": true,
	"hostname": true, "host": true, "gpu": true, "name": true, "ip": true, "address": true,
	"instance-id": true, "builder.owner": true, "builder.team": true, "build_runner": true,
}

const (
	autoscaleLabel = "autoscale" // opts a server into being destroyed when idle
	poolLabel      = "pool"
	poolUntrusted  = "untrusted"
)

// Guardrail names, in the order of Guardrails.Values.
var guardrailNames = []string{
	"disk_warn_free_pct", "disk_crit_free_pct", "inode_warn_free_pct", "inode_crit_free_pct",
	"mem_warn_avail_pct", "mem_crit_avail_pct", "swap_warn_used_pct", "swap_crit_used_pct",
}

var thresholdNames = []string{"cpu_percent", "memory_percent", "disk_percent"}

// Guardrails are a server's saved capacity overrides.
type Guardrails struct {
	Values    [8]*float64 `json:"values"`
	AutoClean bool        `json:"auto_clean"`
}

// Profile is what can be copied from a server. A nil Guardrails saved none.
type Profile struct {
	Labels      map[string]string `json:"labels"`
	Thresholds  [3]*int           `json:"thresholds"`
	Guardrails  *Guardrails       `json:"guardrails,omitempty"`
	PatchSafety bool              `json:"patch_safety"`
}

// Change is one value that would move, or why it is left alone.
type Change struct {
	Section string `json:"section"`
	Name    string `json:"name"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Skipped string `json:"skipped,omitempty"`
}

func num[T int | float64](v *T) string {
	// ref: f2d5c397ee7c
	if v == nil {
		return "default"
	}
	return strconv.FormatFloat(float64(*v), 'f', -1, 64)
}

// Merge applies the chosen sections of source onto target and lists what changes.
func Merge(source, target Profile, sections []string) (Profile, []Change) {
	out := target
	out.Labels = maps.Clone(target.Labels)
	if out.Labels == nil {
		out.Labels = map[string]string{}
	}
	changes := []Change{}
	if slices.Contains(sections, SectionLabels) {
		for _, k := range slices.Sorted(maps.Keys(source.Labels)) {
			v := source.Labels[k]
			current, had := target.Labels[k]
			if had && current == v {
				continue
			}
			c := Change{Section: SectionLabels, Name: k, Before: current, After: v}
			switch {
			case machineLabels[k]:
				c.Skipped = "describes the machine itself"
			case k == autoscaleLabel:
				c.Skipped = "would let the server be removed when idle"
			case k == poolLabel && current == poolUntrusted:
				c.Skipped = "an untrusted build server never becomes trusted this way"
			default:
				out.Labels[k] = v
			}
			changes = append(changes, c)
		}
	}
	if slices.Contains(sections, SectionThresholds) {
		for i, name := range thresholdNames {
			if before, after := num(target.Thresholds[i]), num(source.Thresholds[i]); before != after {
				changes = append(changes, Change{Section: SectionThresholds, Name: name, Before: before, After: after})
			}
		}
		out.Thresholds = source.Thresholds
	}
	if slices.Contains(sections, SectionGuardrails) && source.Guardrails != nil {
		var old Guardrails
		if target.Guardrails != nil {
			old = *target.Guardrails
		}
		for i, name := range guardrailNames {
			if before, after := num(old.Values[i]), num(source.Guardrails.Values[i]); before != after {
				changes = append(changes, Change{Section: SectionGuardrails, Name: name, Before: before, After: after})
			}
		}
		if old.AutoClean != source.Guardrails.AutoClean {
			changes = append(changes, Change{Section: SectionGuardrails, Name: "auto_clean",
				Before: strconv.FormatBool(old.AutoClean), After: strconv.FormatBool(source.Guardrails.AutoClean)})
		}
		out.Guardrails = source.Guardrails
	}
	if slices.Contains(sections, SectionPatchSafety) && source.PatchSafety != target.PatchSafety {
		changes = append(changes, Change{Section: SectionPatchSafety, Name: "backup_before_patching",
			Before: strconv.FormatBool(target.PatchSafety), After: strconv.FormatBool(source.PatchSafety)})
		out.PatchSafety = source.PatchSafety
	}
	return out, changes
}

// Sections is every section in apply order.
func Sections() []string {
	return []string{SectionLabels, SectionThresholds, SectionGuardrails, SectionPatchSafety}
}

// Fingerprint ties an apply to the preview the user saw.
func Fingerprint(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}
