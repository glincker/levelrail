package runtimesettings

// KeyUpgradeRehearsalDataExpansion is how many times larger than its backup a database's
// data is assumed to be when a rehearsal checks disk headroom.
const KeyUpgradeRehearsalDataExpansion = "databases.upgrade_rehearsal_data_expansion"

func init() {
	// ref: 95109491ffa2
	registerLimitInt(KeyUpgradeRehearsalDataExpansion, "APP_UPGRADE_REHEARSAL_DATA_EXPANSION", "5",
		"Upgrade rehearsal: assumed data size per backup byte",
		"How many times larger than its newest backup a database's data is assumed to be when checking disk space for a rehearsal, from 1 to 100.", 1, 100)
}
