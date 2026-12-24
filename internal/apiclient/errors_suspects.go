package apiclient

import (
	"context"
	"time"
)

// ErrorSuspectNote mirrors internal/api's suspectNote.
type ErrorSuspectNote struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ErrorSuspectDeploy mirrors internal/api's suspectDeploy.
type ErrorSuspectDeploy struct {
	DeployID  string    `json:"deploy_id"`
	Image     string    `json:"image"`
	CommitSHA string    `json:"commit_sha,omitempty"`
	LiveAt    time.Time `json:"live_at"`
	Live      bool      `json:"live"`
}

// ErrorSuspectCommit mirrors internal/api's suspectCommit.
type ErrorSuspectCommit struct {
	SHA        string    `json:"sha"`
	Summary    string    `json:"summary"`
	Author     string    `json:"author,omitempty"`
	AuthoredAt time.Time `json:"authored_at"`
	URL        string    `json:"url,omitempty"`
	Likely     bool      `json:"likely"`
	Files      []string  `json:"files,omitempty"`
}

// ErrorSuspects mirrors internal/api's errorSuspectsResource.
type ErrorSuspects struct {
	Fingerprint  string               `json:"fingerprint"`
	FirstSeen    time.Time            `json:"first_seen"`
	MatchedBy    string               `json:"matched_by,omitempty"`
	Deploy       *ErrorSuspectDeploy  `json:"deploy,omitempty"`
	Previous     *ErrorSuspectDeploy  `json:"previous,omitempty"`
	Commits      []ErrorSuspectCommit `json:"commits"`
	CommitsTotal int                  `json:"commits_total"`
	StackFiles   []string             `json:"stack_files"`
	Notes        []ErrorSuspectNote   `json:"notes"`
	Markdown     string               `json:"markdown"`
}

// GetErrorSuspects calls GET /api/v1/apps/{name}/errors/{fingerprint}/suspects.
func (c *Client) GetErrorSuspects(ctx context.Context, app, fingerprint string) (ErrorSuspects, error) {
	return getJSON[ErrorSuspects](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/errors/"+PathEscape(fingerprint)+"/suspects")
}
