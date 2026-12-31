package core

import "sync/atomic"

// Reasons a database question plan or answer carries; the API and UI report them as the state.
const (
	DatabaseAskRun         = "run"
	DatabaseAskDisabled    = "disabled"
	DatabaseAskDatabaseOff = "database_off"
	DatabaseAskNoProvider  = "no_provider"
	DatabaseAskUnsupported = "unsupported"
	DatabaseAskEmpty       = "empty"
	DatabaseAskTooLong     = "too_long"
	DatabaseAskOverBudget  = "over_budget"
)

// DatabaseAskFacts is what the server knows before it sends a schema and a question to a model.
type DatabaseAskFacts struct {
	Enabled            bool
	DatabaseEnabled    bool
	ProviderConfigured bool
	SQLEngine          bool
	QuestionChars      int
	MaxQuestionChars   int
	OverBudget         bool
}

// DatabaseAskPlan says whether a question may be sent to the AI provider.
type DatabaseAskPlan struct {
	Run    bool
	Reason string
}

// DatabaseAskDecider decides whether a question about a database reaches a model.
type DatabaseAskDecider interface {
	DecideDatabaseAsk(f DatabaseAskFacts) DatabaseAskPlan
}

var databaseAskDecider atomic.Pointer[DatabaseAskDecider]

// DatabaseAsks returns the active decider.
func DatabaseAsks() DatabaseAskDecider {
	if d := databaseAskDecider.Load(); d != nil {
		return *d
	}
	return basicDatabaseAskDecider{}
}

// SetDatabaseAskDecider installs a decider; nil restores the built-in one.
func SetDatabaseAskDecider(d DatabaseAskDecider) {
	if d == nil {
		databaseAskDecider.Store(nil)
		return
	}
	databaseAskDecider.Store(&d)
}

type basicDatabaseAskDecider struct{}

// DecideDatabaseAsk runs only when both switches are on, a provider is configured and the question fits.
func (basicDatabaseAskDecider) DecideDatabaseAsk(f DatabaseAskFacts) DatabaseAskPlan {
	switch {
	case !f.Enabled:
		return DatabaseAskPlan{Reason: DatabaseAskDisabled}
	case !f.DatabaseEnabled:
		return DatabaseAskPlan{Reason: DatabaseAskDatabaseOff}
	case !f.SQLEngine:
		return DatabaseAskPlan{Reason: DatabaseAskUnsupported}
	case !f.ProviderConfigured:
		return DatabaseAskPlan{Reason: DatabaseAskNoProvider}
	case f.QuestionChars == 0:
		return DatabaseAskPlan{Reason: DatabaseAskEmpty}
	case f.MaxQuestionChars > 0 && f.QuestionChars > f.MaxQuestionChars:
		return DatabaseAskPlan{Reason: DatabaseAskTooLong}
	case f.OverBudget:
		return DatabaseAskPlan{Reason: DatabaseAskOverBudget}
	}
	return DatabaseAskPlan{Run: true, Reason: DatabaseAskRun}
}
