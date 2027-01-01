package runtimesettings

// KeyDatabaseOomScoreAdj is the setting key for the database OOM killer bias.
const KeyDatabaseOomScoreAdj = "databases.oom_score_adj"

func init() {
	// ref: 1224bf6d9bbe
	Register(Definition{
		Key: KeyDatabaseOomScoreAdj, Category: CategoryDeploys, Kind: KindInt, Default: "-400",
		Env: "APP_DATABASE_OOM_SCORE_ADJ", Apply: ApplyLive, CheckValue: intRangeCheck(-899, 0),
		Title:       "Database OOM score",
		Description: "How strongly the kernel avoids killing database containers when memory runs out, from -899 to 0. Lower is safer for the database and 0 turns it off. Applies when a database container is next created.",
	})
}
