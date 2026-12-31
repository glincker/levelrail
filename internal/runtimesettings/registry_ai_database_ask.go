package runtimesettings

// Asking a database a question in plain language: the instance switch and its bounds.
const (
	KeyDatabaseAskEnabled          = "ai.database_ask.enabled"
	KeyDatabaseAskMaxTables        = "ai.database_ask.max_tables"
	KeyDatabaseAskMaxColumns       = "ai.database_ask.max_columns"
	KeyDatabaseAskMaxQuestionChars = "ai.database_ask.max_question_chars"
	KeyDatabaseAskTimeout          = "ai.database_ask.timeout_seconds"
	KeyDatabaseAskPerUserPerMinute = "ai.database_ask.per_user_per_minute"
)

func init() {
	Register(Definition{
		Key: KeyDatabaseAskEnabled, Category: CategorySecurity, Kind: KindBool, Default: "false", Apply: ApplyLive,
		Title: "Ask a database in plain language",
		Description: "Lets a database that has opted in turn a question into a read-only SQL statement. " +
			"Table names, column names, column types and the question are sent to the AI provider; row values are not. Off by default.",
	})
	Register(Definition{
		Key: KeyDatabaseAskMaxTables, Category: CategorySecurity, Kind: KindInt, Default: "200", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 2000),
		Title:       "Database question table limit",
		Description: "Most tables described to the AI provider for one question; tables named like the question come first. From 1 to 2000.",
	})
	Register(Definition{
		Key: KeyDatabaseAskMaxColumns, Category: CategorySecurity, Kind: KindInt, Default: "2000", Apply: ApplyLive,
		CheckValue:  intRangeCheck(10, 20000),
		Title:       "Database question column limit",
		Description: "Most columns described to the AI provider for one question. From 10 to 20000.",
	})
	Register(Definition{
		Key: KeyDatabaseAskMaxQuestionChars, Category: CategorySecurity, Kind: KindInt, Default: "1000", Apply: ApplyLive,
		CheckValue:  intRangeCheck(20, 8000),
		Title:       "Database question length limit",
		Description: "Longest question accepted, in characters. From 20 to 8000.",
	})
	Register(Definition{
		Key: KeyDatabaseAskTimeout, Category: CategorySecurity, Kind: KindInt, Default: "30", Apply: ApplyLive,
		CheckValue:  intRangeCheck(2, 120),
		Title:       "Database question timeout in seconds",
		Description: "How long one question waits for the AI provider. From 2 to 120.",
	})
	Register(Definition{
		Key: KeyDatabaseAskPerUserPerMinute, Category: CategorySecurity, Kind: KindInt, Default: "10", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 600),
		Title:       "Database questions per user per minute",
		Description: "How many questions one user or token may send each minute. From 1 to 600.",
	})
}
