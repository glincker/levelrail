package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CollationIndex is one index of a check. It names objects, never row values.
type CollationIndex struct {
	Database   string `json:"database"`
	Schema     string `json:"schema"`
	Table      string `json:"table"`
	Index      string `json:"index"`
	Columns    string `json:"columns,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	Bytes      int64  `json:"bytes"`
	Unique     bool   `json:"unique"`
	Blocking   bool   `json:"blocking"`
	Leftover   bool   `json:"leftover,omitempty"`
}

// CollationExtension is installed in another version than the image ships.
type CollationExtension struct {
	Name      string `json:"name"`
	Installed string `json:"installed"`
	Available string `json:"available"`
}

// CollationDatabase is the verdict on one database of the server.
type CollationDatabase struct {
	Name           string               `json:"name"`
	State          string               `json:"state"`
	Reason         string               `json:"reason,omitempty"`
	Recorded       string               `json:"recorded,omitempty"`
	Actual         string               `json:"actual,omitempty"`
	Indexes        int                  `json:"indexes"`
	Bytes          int64                `json:"bytes"`
	TextPartitions int                  `json:"text_partitions"`
	Extensions     []CollationExtension `json:"extensions"`
}

// CollationCheck mirrors GET /api/v1/databases/{name}/collation.
type CollationCheck struct {
	Database    string              `json:"database"`
	State       string              `json:"state"`
	Summary     string              `json:"summary"`
	Library     string              `json:"library,omitempty"`
	Major       int                 `json:"major"`
	Indexes     int                 `json:"indexes"`
	Bytes       int64               `json:"bytes"`
	Blocking    int                 `json:"blocking"`
	Leftovers   int                 `json:"leftovers"`
	FreeBytes   int64               `json:"free_bytes"`
	NeedBytes   int64               `json:"need_bytes"`
	ReadCopies  int                 `json:"read_copies"`
	Databases   []CollationDatabase `json:"databases"`
	Rebuild     []CollationIndex    `json:"rebuild"`
	Unusable    []CollationIndex    `json:"unusable"`
	Truncated   bool                `json:"truncated"`
	CanRebuild  bool                `json:"can_rebuild"`
	RefusedCode string              `json:"refused_code,omitempty"`
	Refused     string              `json:"refused,omitempty"`
	PlanHash    string              `json:"plan_hash"`
	MayAct      bool                `json:"may_act"`
	CheckedAt   string              `json:"checked_at"`
	Run         *CollationRun       `json:"run,omitempty"`
}

// CollationProblem is something a rebuild left for a person.
type CollationProblem struct {
	Kind       string `json:"kind"`
	Database   string `json:"database"`
	Schema     string `json:"schema,omitempty"`
	Table      string `json:"table,omitempty"`
	Index      string `json:"index,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	Columns    string `json:"columns,omitempty"`
	Groups     *int64 `json:"groups,omitempty"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message"`
}

// CollationRun is one rebuild.
type CollationRun struct {
	ID           string             `json:"id"`
	DatabaseName string             `json:"database_name"`
	Status       string             `json:"status"`
	Summary      string             `json:"summary"`
	Error        string             `json:"error,omitempty"`
	Stopping     bool               `json:"stopping"`
	StartedAt    string             `json:"started_at"`
	FinishedAt   string             `json:"finished_at,omitempty"`
	Total        int                `json:"total"`
	Done         int                `json:"done"`
	TotalBytes   int64              `json:"total_bytes"`
	DoneBytes    int64              `json:"done_bytes"`
	Database     string             `json:"database,omitempty"`
	Current      string             `json:"current,omitempty"`
	Accepted     []string           `json:"accepted"`
	Problems     []CollationProblem `json:"problems"`
}

// CollationRebuildRequest mirrors the body of POST .../collation/rebuild.
type CollationRebuildRequest struct {
	PlanHash        string `json:"plan_hash"`
	Confirm         string `json:"confirm"`
	AllowBlocking   bool   `json:"allow_blocking,omitempty"`
	RemoveLeftovers bool   `json:"remove_leftovers,omitempty"`
}

func collationPath(name string) string {
	// ref: c280dbead3d8
	return "/api/v1/databases/" + url.PathEscape(name) + "/collation"
}

// CheckDatabaseCollation reads which text indexes no longer match the image and changes nothing.
func (c *Client) CheckDatabaseCollation(ctx context.Context, name string) (CollationCheck, error) {
	return getJSON[CollationCheck](ctx, c, collationPath(name))
}

// GetDatabaseCollationRun returns the last rebuild since the control plane started, nil when there is none.
func (c *Client) GetDatabaseCollationRun(ctx context.Context, name string) (*CollationRun, error) {
	out, err := getJSON[struct {
		Run *CollationRun `json:"run"`
	}](ctx, c, collationPath(name)+"/run")
	return out.Run, err
}

// RebuildDatabaseCollation starts a reviewed rebuild.
func (c *Client) RebuildDatabaseCollation(ctx context.Context, name string, in CollationRebuildRequest) (CollationRun, error) {
	var out CollationRun
	err := c.do(ctx, http.MethodPost, collationPath(name)+"/rebuild", in, &out)
	return out, err
}

// StopDatabaseCollation stops a running rebuild. Finished indexes stay.
func (c *Client) StopDatabaseCollation(ctx context.Context, name, runID string) (CollationRun, error) {
	var out CollationRun
	err := c.do(ctx, http.MethodPost, collationPath(name)+"/stop", map[string]string{"run_id": runID}, &out)
	return out, err
}
