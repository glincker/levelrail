package apiclient

import (
	"context"
	"net/http"
	"strconv"
)

// DatabaseSession is one live connection; Started identifies it so a reused id is never acted on.
type DatabaseSession struct {
	ID                 int64   `json:"pid"`
	Started            string  `json:"started"`
	User               string  `json:"user,omitempty"`
	Database           string  `json:"database,omitempty"`
	Client             string  `json:"client,omitempty"`
	App                string  `json:"application,omitempty"`
	LinkedApp          string  `json:"levelrail_app,omitempty"`
	State              string  `json:"state,omitempty"`
	WaitType           string  `json:"wait_type,omitempty"`
	Wait               string  `json:"wait,omitempty"`
	TransactionSeconds int64   `json:"transaction_seconds"`
	StateSeconds       int64   `json:"state_seconds"`
	Statement          string  `json:"statement,omitempty"`
	StatementID        string  `json:"statement_id,omitempty"`
	BlockedBy          []int64 `json:"blocked_by"`
	Protected          string  `json:"protected,omitempty"`
	RollingBack        bool    `json:"rolling_back,omitempty"`
	CanAct             bool    `json:"can_act"`
}

// DatabaseSessionNode is one entry of the blocking tree.
type DatabaseSessionNode struct {
	ID       int64                 `json:"pid"`
	Unknown  bool                  `json:"unknown,omitempty"`
	Children []DatabaseSessionNode `json:"blocks"`
}

// DatabaseSessions is GET /api/v1/databases/{name}/sessions.
type DatabaseSessions struct {
	Database            string                `json:"database"`
	Engine              string                `json:"engine"`
	External            bool                  `json:"external"`
	Sessions            []DatabaseSession     `json:"sessions"`
	Tree                []DatabaseSessionNode `json:"tree"`
	MaxConnections      int                   `json:"max_connections"`
	UsedConnections     int                   `json:"used_connections"`
	ReservedConnections int                   `json:"reserved_connections"`
	Access              DatabaseSessionAccess `json:"access"`
	Truncated           bool                  `json:"truncated"`
	MayAct              bool                  `json:"may_act"`
}

// DatabaseSessionAccess is what the login Levelrail uses may see and do.
type DatabaseSessionAccess struct {
	SeesAll         bool                       `json:"sees_all"`
	CanSignal       bool                       `json:"can_signal"`
	BlockingVisible bool                       `json:"blocking_visible"`
	BlindSpots      []DatabaseSessionBlindSpot `json:"blind_spots"`
	Missing         []string                   `json:"missing_grants"`
}

// DatabaseSessionBlindSpot is a kind of lock wait that could not be read, and why.
type DatabaseSessionBlindSpot struct {
	Locks  string `json:"locks"`
	Cause  string `json:"cause"`
	Detail string `json:"detail,omitempty"`
}

// DatabaseSessionTimeout is a guard setting with its current and suggested value.
type DatabaseSessionTimeout struct {
	Name      string `json:"name"`
	Current   string `json:"current"`
	Suggested string `json:"suggested"`
	Optional  bool   `json:"optional,omitempty"`
	Note      string `json:"note,omitempty"`
}

// DatabaseSessionDiagnosis is GET /api/v1/databases/{name}/sessions/diagnosis.
type DatabaseSessionDiagnosis struct {
	Database  string `json:"database"`
	Engine    string `json:"engine"`
	Diagnosis struct {
		Status   string           `json:"status"`
		Root     *DatabaseSession `json:"root,omitempty"`
		Waiting  int              `json:"waiting"`
		Summary  string           `json:"summary"`
		NextStep string           `json:"next_step"`
	} `json:"diagnosis"`
	Timeouts        []DatabaseSessionTimeout `json:"timeouts"`
	OtherStaged     bool                     `json:"other_changes_staged"`
	PoolerSuggested bool                     `json:"pooler_suggested"`
	MayAct          bool                     `json:"may_act"`
}

// DatabaseSessionAction is the result of cancelling or ending a session.
type DatabaseSessionAction struct {
	Action          string          `json:"action"`
	Session         DatabaseSession `json:"session"`
	Done            bool            `json:"done"`
	SameAppBlocking bool            `json:"same_app_blocking"`
}

// DatabaseSessionTimeoutChange is one setting's old and new value.
type DatabaseSessionTimeoutChange struct {
	Name string `json:"name"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

// DatabaseSessionTimeouts is the result of POST /api/v1/databases/{name}/sessions/timeouts.
type DatabaseSessionTimeouts struct {
	Database string                         `json:"database"`
	Changes  []DatabaseSessionTimeoutChange `json:"changes"`
	Applied  bool                           `json:"applied"`
}

func databaseSessionsPath(name string) string {
	// ref: 435401cfe359
	return "/api/v1/databases/" + PathEscape(name) + "/sessions"
}

// GetDatabaseSessions lists live sessions.
func (c *Client) GetDatabaseSessions(ctx context.Context, name string) (DatabaseSessions, error) {
	return getJSON[DatabaseSessions](ctx, c, databaseSessionsPath(name))
}

// GetDatabaseSessionDiagnosis names the root blocker.
func (c *Client) GetDatabaseSessionDiagnosis(ctx context.Context, name string) (DatabaseSessionDiagnosis, error) {
	return getJSON[DatabaseSessionDiagnosis](ctx, c, databaseSessionsPath(name)+"/diagnosis")
}

// StopDatabaseSession cancels a session's statement or ends it; action is "cancel" or "end".
// A cancel needs the shown session's StatementID.
func (c *Client) StopDatabaseSession(ctx context.Context, name, action string, pid int64, started, statementID string) (DatabaseSessionAction, error) {
	var out DatabaseSessionAction
	path := databaseSessionsPath(name) + "/" + strconv.FormatInt(pid, 10) + "/" + PathEscape(action)
	err := c.do(ctx, http.MethodPost, path, map[string]any{"started": started, "statement_id": statementID}, &out)
	return out, err
}

// SetDatabaseSessionTimeouts applies session timeouts; expected holds the values that were shown. It restarts the database.
func (c *Client) SetDatabaseSessionTimeouts(ctx context.Context, name string, set, expected map[string]string) (DatabaseSessionTimeouts, error) {
	var out DatabaseSessionTimeouts
	err := c.do(ctx, http.MethodPost, databaseSessionsPath(name)+"/timeouts",
		map[string]any{"set": set, "expected": expected, "confirm": true}, &out)
	return out, err
}
