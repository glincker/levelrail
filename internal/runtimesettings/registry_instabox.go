package runtimesettings

// Limits on the InstaBox sandbox hub.
const (
	KeyInstaBoxDefaultTTLSecs = "instabox.default_ttl_secs"
	KeyInstaBoxMaxBoxes       = "instabox.max_boxes"
	KeyInstaBoxCallsPerMinute = "instabox.calls_per_minute"
	KeyInstaBoxMaxExecs       = "instabox.max_concurrent_execs"
	KeyInstaBoxSnapshotPrompt = "instabox.snapshot_prompt_secs"
)

func init() {
	// ref: 02d4cbbd0165
	Register(Definition{
		Key: KeyInstaBoxDefaultTTLSecs, Category: CategoryDeploys, Kind: KindInt, Default: "3600",
		Env: "APP_INSTABOX_DEFAULT_TTL_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(60, 86400),
		Title:       "Sandbox box lifetime",
		Description: "Seconds after which InstaBox deletes a box created here when no lifetime is given, from 60 to 86400. Every box gets a lifetime.",
	})
	Register(Definition{
		Key: KeyInstaBoxMaxBoxes, Category: CategoryDeploys, Kind: KindInt, Default: "3",
		Env: "APP_INSTABOX_MAX_BOXES", Apply: ApplyLive, CheckValue: intRangeCheck(1, 50),
		Title:       "Sandbox box limit",
		Description: "Most boxes created here that may exist at once on one InstaBox account, from 1 to 50. Guards spend.",
	})
	Register(Definition{
		Key: KeyInstaBoxCallsPerMinute, Category: CategoryDeploys, Kind: KindInt, Default: "60",
		Env: "APP_INSTABOX_CALLS_PER_MINUTE", Apply: ApplyLive, CheckValue: intRangeCheck(1, 600),
		Title:       "Sandbox request limit",
		Description: "Sandbox requests sent on to InstaBox per minute for one account, from 1 to 600. More are refused until the minute passes.",
	})
	Register(Definition{
		Key: KeyInstaBoxMaxExecs, Category: CategoryDeploys, Kind: KindInt, Default: "4",
		Env: "APP_INSTABOX_MAX_CONCURRENT_EXECS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 32),
		Title:       "Sandbox commands at once",
		Description: "Most commands that may run at the same time on one InstaBox account, from 1 to 32. More are refused.",
	})
	Register(Definition{
		Key: KeyInstaBoxSnapshotPrompt, Category: CategoryDeploys, Kind: KindInt, Default: "600",
		Env: "APP_INSTABOX_SNAPSHOT_PROMPT_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(60, 86400),
		Title:       "Sandbox snapshot reminder",
		Description: "Seconds before a box is deleted at which the dashboard offers to save a snapshot, from 60 to 86400.",
	})
}
