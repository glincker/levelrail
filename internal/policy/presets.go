package policy

// Preset ids; names and texts live in the clients.
const (
	PresetStartSafe  = "start_safe"
	PresetProduction = "production"
	PresetStrict     = "strict"
)

// Preset is a starting rule set to load into the editor. Nothing applies one by itself.
type Preset struct {
	ID    string `json:"id"`
	Rules Set    `json:"rules"`
}

// presetRules need no list or number from the operator.
var presetRules = []string{
	RuleForbidPrivileged, RuleForbidHostMounts, RuleForbidLatestTag, RuleRequireLimits, RuleRequireReadiness,
	RuleRequireReadOnlyRoot, RuleRequireEgressPolicy, RuleRequireBackup,
}

// Presets returns the starting points, safest to adopt first.
func Presets() []Preset {
	// ref: 01a82016dd16
	all := func(mode Mode) Set {
		s := Set{}
		for _, id := range presetRules {
			s[id] = Rule{Mode: mode}
		}
		return s
	}
	production := all(ModeEnforce)
	for _, id := range []string{RuleRequireReadOnlyRoot, RuleRequireEgressPolicy, RuleRequireBackup} {
		production[id] = Rule{Mode: ModeWarn}
	}
	strict := all(ModeEnforce)
	// Warn only: an image built on this server has no registry digest.
	strict[RuleRequireDigest] = Rule{Mode: ModeWarn}
	strict[RuleProvenRestore] = Rule{Mode: ModeWarn}
	return []Preset{
		{ID: PresetStartSafe, Rules: all(ModeWarn)},
		{ID: PresetProduction, Rules: production},
		{ID: PresetStrict, Rules: strict},
	}
}
