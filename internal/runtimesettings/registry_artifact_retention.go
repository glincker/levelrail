package runtimesettings

// Pipeline artifact retention defaults; a project's own limits override them.
const (
	KeyArtifactKeepRuns = "retention.pipeline_artifact_keep_runs"
	KeyArtifactKeepDays = "retention.pipeline_artifact_keep_days"
)

func init() {
	// ref: ec97b79a0918
	for _, d := range []struct{ key, title, desc string }{
		{KeyArtifactKeepRuns, "Keep pipeline artifacts of the newest runs per project",
			"Cleanup removes pipeline artifacts of older runs beyond this many runs per project. A project can set its own value. 0 keeps every run."},
		{KeyArtifactKeepDays, "Keep pipeline artifacts for (days)",
			"Cleanup removes pipeline artifacts older than this many days. A project can set its own value. 0 keeps them until they expire."},
	} {
		Register(Definition{
			Key: d.key, Category: CategoryRetention, Kind: KindInt, Default: "0",
			Apply: ApplyLive, CheckValue: NonNegativeCheck,
			TitleKey: "runtimeSettings:items." + d.key + ".title", DescKey: "runtimeSettings:items." + d.key + ".description",
			Title: d.title, Description: d.desc,
		})
	}
}
