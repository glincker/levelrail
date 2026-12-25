// Package dbsessions lists a SQL database's live sessions, shows who blocks whom and stops one of them.
package dbsessions

import (
	"errors"
	"time"
)

// Kinds of session that are never offered for cancel or end.
const (
	ProtectedReplication = "replication"
	ProtectedBackup      = "backup"
	ProtectedMaintenance = "maintenance"
	ProtectedLevelrail   = "levelrail"
)

// TableRestorePrefix starts the id a table restore sets as its application name.
const TableRestorePrefix = "tbr_"

// Kinds of lock wait an engine publishes separately.
const (
	LocksRow      = "row"
	LocksMetadata = "metadata"
)

// Causes of lock waits that could not be read.
const (
	CauseNoGrant     = "no_grant"
	CauseTimeout     = "timeout"
	CauseUnsupported = "unsupported"
	CauseDisabled    = "disabled"
	CauseFailed      = "failed"
)

// Actions on a session.
const (
	ActionCancel = "cancel"
	ActionEnd    = "end"
)

var (
	// ErrGone means the id and start time no longer name a live session.
	ErrGone = errors.New("this session is already gone")
	// ErrStatementChanged means the session no longer runs the statement that was shown.
	ErrStatementChanged = errors.New("this statement has already finished or changed, read the sessions again")
	// ErrConnectionsExhausted means the server has no connection left for this reading.
	ErrConnectionsExhausted = errors.New("every connection of this database is in use")
	// ErrProtected means the session belongs to replication, backup, maintenance or Levelrail.
	ErrProtected = errors.New("this session cannot be cancelled or ended")
	// ErrRollingBack means the session was already ended and is undoing its work.
	ErrRollingBack = errors.New("this session is already rolling back, wait for it to finish")
	// ErrNoGrant means the login may not signal another user's session.
	ErrNoGrant = errors.New("this login may not cancel or end another user's session")
	// ErrUnsupported means the engine has no session view.
	ErrUnsupported = errors.New("live sessions are available for Postgres, MySQL and MariaDB only")
)

// EngineError carries the database's own refusal, masked and cut. Code is MySQL's error number.
type EngineError struct{ Message, Code string }

func (e *EngineError) Error() string { return e.Message }

// Session is one live connection.
type Session struct {
	ID int64 `json:"pid"`
	// Started identifies this exact session, so a reused id is never acted on.
	Started   string `json:"started"`
	User      string `json:"user,omitempty"`
	Database  string `json:"database,omitempty"`
	Client    string `json:"client,omitempty"`
	App       string `json:"application,omitempty"`
	LinkedApp string `json:"levelrail_app,omitempty"`
	State     string `json:"state,omitempty"`
	WaitType  string `json:"wait_type,omitempty"`
	Wait      string `json:"wait,omitempty"`
	// TransactionSeconds is 0 when no transaction is open.
	TransactionSeconds int64  `json:"transaction_seconds"`
	StateSeconds       int64  `json:"state_seconds"`
	Statement          string `json:"statement,omitempty"`
	// StatementID names the statement shown, so a cancel never hits a later one.
	StatementID string  `json:"statement_id,omitempty"`
	BlockedBy   []int64 `json:"blocked_by"`
	Protected   string  `json:"protected,omitempty"`
	RollingBack bool    `json:"rolling_back,omitempty"`
	CanAct      bool    `json:"can_act"`
	// digest is the plain hash MySQL compares before it cancels; it never leaves the server.
	digest string
}

// Ref names one session, and for a cancel the statement it was running.
type Ref struct {
	ID        int64
	Started   string
	Statement string
}

// BlindSpot is a kind of lock wait that could not be read, and why.
type BlindSpot struct {
	Locks  string `json:"locks"`
	Cause  string `json:"cause"`
	Detail string `json:"detail,omitempty"`
}

// Access is what the login Levelrail uses may see and do.
type Access struct {
	SeesAll   bool `json:"sees_all"`
	CanSignal bool `json:"can_signal"`
	// BlockingVisible is false when a lock wait this engine can publish was not read.
	BlockingVisible bool        `json:"blocking_visible"`
	BlindSpots      []BlindSpot `json:"blind_spots"`
	Missing         []string    `json:"missing_grants"`
}

// Snapshot is one reading of a database's sessions.
type Snapshot struct {
	Sessions            []Session `json:"sessions"`
	MaxConnections      int       `json:"max_connections"`
	UsedConnections     int       `json:"used_connections"`
	ReservedConnections int       `json:"reserved_connections"`
	Access              Access    `json:"access"`
	Truncated           bool      `json:"truncated"`
	login, host         string
}

// Options bound one reading.
type Options struct {
	Timeout     time.Duration
	MaxSessions int
	// StatementChars cuts statement text; 0 withholds it.
	StatementChars int
	// AppIPs maps a container address to its Levelrail app.
	AppIPs map[string]string
	// first lists sessions that must not fall off the end of a cut list.
	first []int64
}

// ref: efcaa635ced6
