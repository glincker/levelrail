package runtimesettings

// KeyCPDRDrillTarget is the longest restore drill, in minutes, the doctor accepts as healthy.
const KeyCPDRDrillTarget = "cp_dr.drill_target_minutes"

func init() {
	Register(Definition{
		Key: KeyCPDRDrillTarget, Category: CategoryRetention, Kind: KindInt, Default: "0",
		Env: "APP_CONTROL_PLANE_DR_DRILL_TARGET_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10080),
		Title:       "Control plane restore drill target (minutes)",
		Description: "The doctor warns when the last restore drill took longer than this, a stand-in for the recovery time you can accept. 0 turns the check off. A real restore also needs a machine and DNS, so the drill time is a lower bound.",
	})
}
