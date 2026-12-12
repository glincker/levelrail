package runtimesettings

// KeyPromoteVulnGate is the lowest finding severity that stops a promotion into a protected environment.
const KeyPromoteVulnGate = "promote.vuln_gate"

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
}
