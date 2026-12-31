package runtimesettings

// Registered caps for the operator's chart notes.
const (
	KeyChartNotesMaxPerApp    = "charts.notes_max_per_app"
	KeyChartNoteMaxOffsetDays = "charts.note_max_offset_days"
)

func init() {
	// ref: a54c1da1741a
	// The upper bound is the number of notes the list returns, so no saved note is ever out of reach.
	registerLimit(Definition{
		Key: KeyChartNotesMaxPerApp, Category: CategoryDeploys, Default: "500", Env: "APP_CHART_NOTES_MAX_PER_APP", Apply: ApplyLive,
		Title:       "Chart notes per app",
		Description: "Most chart notes one app can hold. From 1 to 500. Saved notes are kept when the value is lowered.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyChartNoteMaxOffsetDays, Category: CategoryDeploys, Default: "366", Env: "APP_CHART_NOTE_MAX_OFFSET_DAYS", Apply: ApplyLive,
		Title:       "Chart note time range",
		Description: "How many days before or after now a chart note may mark. From 1 to 3650.",
	}, 1, 3650)
}
