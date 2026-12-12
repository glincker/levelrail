package runtimesettings

// KeyPromoteVulnGate is the lowest finding severity that stops a promotion into a protected environment.
const KeyPromoteVulnGate = "promote.vuln_gate"

// KeyPromoteVulnGateAction picks what a gate hit does: refuse the promote or hand it to the approvers.
const KeyPromoteVulnGateAction = "promote.vuln_gate_action"

func init() {
	// ref: 6c768cf4f524
	Register(Definition{
		Key: KeyPromoteVulnGate, Category: CategorySecurity, Kind: KindString, Default: "off", Apply: ApplyLive,
		Risk:          RiskWeakensSecurity,
		StrengthOrder: []string{"off", "critical", "high", "medium", "low"},
		CheckValue:    oneOfCheck("off", "critical", "high", "medium", "low"),
		Title:         "Vulnerability gate on promote",
		Description:   "Promoting an image into a protected environment stops when its latest scan has findings at or above this severity. off only reports the findings. A promote with force set goes through anyway. Images without a finished scan are not stopped. Applies to the next promote.",
	})
	Register(Definition{
		Key: KeyPromoteVulnGateAction, Category: CategorySecurity, Kind: KindString, Default: "block", Apply: ApplyLive,
		Risk:          RiskWeakensSecurity,
		StrengthOrder: []string{"hold", "block"},
		CheckValue:    oneOfCheck("block", "hold"),
		Title:         "Vulnerability gate action",
		Description:   "What a hit of the promote vulnerability gate does. block refuses the promote unless force is set. hold lets it through to the approvers of the protected environment, who see the findings next to the request. Applies to the next promote.",
	})
}
