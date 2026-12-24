package attention

// Kinds of a scheduled SQL statement that needs its creator.
const (
	// KindSQLSchedulePaused is a schedule the platform switched off, not one a person paused.
	KindSQLSchedulePaused = "sql_schedule_paused"
	// KindSQLScheduleFailing is an enabled schedule whose newest runs all failed.
	KindSQLScheduleFailing = "sql_schedule_failing"
)

// ref: cc6a1c05f281
