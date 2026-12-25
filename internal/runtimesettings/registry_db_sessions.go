package runtimesettings

import (
	"context"
	"time"
)

// Registered keys for the live database sessions view.
const (
	KeyDBSessionsTimeoutSeconds     = "databases.sessions_timeout_seconds"
	KeyDBSessionsMax                = "databases.sessions_max"
	KeyDBSessionsStatementChars     = "databases.sessions_statement_chars"
	KeyDBSessionsMinIntervalSeconds = "databases.sessions_min_interval_seconds"
	KeyDBSessionsPollSeconds        = "databases.sessions_poll_seconds"
	KeyDBSessionsStatementTimeoutMs = "databases.sessions_statement_timeout_ms"
	KeyDBSessionsIdleTxTimeoutMs    = "databases.sessions_idle_tx_timeout_ms"
	KeyDBSessionsLockWaitSeconds    = "databases.sessions_mysql_lock_wait_timeout_seconds"
	KeyDBSessionsConnectionPercent  = "databases.sessions_connection_percent"
)

func init() {
	// ref: 2d5e1da5c13f
	def := func(key, env, dflt, title, desc string, lo, hi int) {
		registerLimit(Definition{Key: key, Category: CategoryObservability, Default: dflt, Env: env, Apply: ApplyLive,
			Title: title, Description: desc}, lo, hi)
	}
	def(KeyDBSessionsTimeoutSeconds, "APP_DATABASES_SESSIONS_TIMEOUT_SECONDS", "10", "Live activity: query timeout (seconds)",
		"Longest one reading or action may run against a database. From 1 to 120.", 1, 120)
	def(KeyDBSessionsMax, "APP_DATABASES_SESSIONS_MAX", "500", "Live activity: session limit",
		"Most sessions one reading returns; blockers are listed first. From 10 to 5000.", 10, 5000)
	def(KeyDBSessionsStatementChars, "APP_DATABASES_SESSIONS_STATEMENT_CHARS", "200", "Live activity: statement length",
		"Characters of statement text shown, after literals are masked. 0 withholds statement text. From 0 to 300.", 0, 300)
	def(KeyDBSessionsMinIntervalSeconds, "APP_DATABASES_SESSIONS_MIN_INTERVAL_SECONDS", "3", "Live activity: minimum interval (seconds)",
		"A database is asked for its sessions at most this often; 0 asks every time. From 0 to 300.", 0, 300)
	def(KeyDBSessionsPollSeconds, "APP_DATABASES_SESSIONS_POLL_SECONDS", "5", "Live activity: refresh interval (seconds)",
		"How often an open, visible page reads the sessions again. From 2 to 600.", 2, 600)
	def(KeyDBSessionsStatementTimeoutMs, "APP_DATABASES_SESSIONS_STATEMENT_TIMEOUT_MS", "60000", "Live activity: optional statement timeout (ms)",
		"The Postgres statement_timeout offered as an option, never by default. It cancels every longer statement on the server, including migrations, index builds and reports. From 1000 to 86400000.", 1000, 86400000)
	def(KeyDBSessionsIdleTxTimeoutMs, "APP_DATABASES_SESSIONS_IDLE_TX_TIMEOUT_MS", "300000", "Live activity: suggested idle transaction timeout (ms)",
		"The Postgres idle_in_transaction_session_timeout offered. From 1000 to 86400000.", 1000, 86400000)
	def(KeyDBSessionsLockWaitSeconds, "APP_DATABASES_SESSIONS_MYSQL_LOCK_WAIT_TIMEOUT_SECONDS", "20", "Live activity: suggested MySQL lock wait timeout (seconds)",
		"The MySQL and MariaDB innodb_lock_wait_timeout offered; a statement that waits longer for a row lock fails instead of joining the queue. From 1 to 3600.", 1, 3600)
	def(KeyDBSessionsConnectionPercent, "APP_DATABASES_SESSIONS_CONNECTION_PERCENT", "80", "Live activity: connections nearly full (percent)",
		"Share of the maximum connections at which the diagnosis reports them as nearly full. From 1 to 100.", 1, 100)
}

// DBSessionSettings are the live sessions view's values, read fresh on every request.
type DBSessionSettings struct {
	Timeout                time.Duration
	MaxSessions            int
	StatementChars         int
	MinInterval            time.Duration
	PollSeconds            int
	StatementTimeoutMs     int
	IdleTxTimeoutMs        int
	LockWaitTimeoutSeconds int
	ConnectionPercent      int
}

// DBSessions reads every live sessions setting.
func (s *Service) DBSessions(ctx context.Context) DBSessionSettings {
	return DBSessionSettings{
		Timeout:                time.Duration(s.Limit(ctx, KeyDBSessionsTimeoutSeconds)) * time.Second,
		MaxSessions:            s.Limit(ctx, KeyDBSessionsMax),
		StatementChars:         s.Limit(ctx, KeyDBSessionsStatementChars),
		MinInterval:            time.Duration(s.Limit(ctx, KeyDBSessionsMinIntervalSeconds)) * time.Second,
		PollSeconds:            s.Limit(ctx, KeyDBSessionsPollSeconds),
		StatementTimeoutMs:     s.Limit(ctx, KeyDBSessionsStatementTimeoutMs),
		IdleTxTimeoutMs:        s.Limit(ctx, KeyDBSessionsIdleTxTimeoutMs),
		LockWaitTimeoutSeconds: s.Limit(ctx, KeyDBSessionsLockWaitSeconds),
		ConnectionPercent:      s.Limit(ctx, KeyDBSessionsConnectionPercent),
	}
}
