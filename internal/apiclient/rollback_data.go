package apiclient

import (
	"context"
	"net/http"
)

// RollbackData says whether the release of a past deploy still works with each linked database.
type RollbackData struct {
	Verdict   string                 `json:"verdict"`
	Databases []RollbackDataDatabase `json:"databases"`
}

// RollbackDataDatabase is the verdict for one database.
type RollbackDataDatabase struct {
	Name          string               `json:"name"`
	Engine        string               `json:"engine,omitempty"`
	Verdict       string               `json:"verdict"`
	Why           string               `json:"why,omitempty"`
	EnvKeys       []string             `json:"env_keys,omitempty"`
	Reasons       []RollbackDataReason `json:"reasons"`
	CheckedAt     string               `json:"checked_at,omitempty"`
	Recovery      RollbackDataRecovery `json:"recovery"`
	DetailsHidden bool                 `json:"details_hidden"`
}

// RollbackDataReason is one schema change the older release may trip over.
type RollbackDataReason struct {
	Object   string `json:"object"`
	Table    string `json:"table,omitempty"`
	Name     string `json:"name"`
	Change   string `json:"change"`
	At       string `json:"at"`
	DeployID string `json:"deploy_id,omitempty"`
}

// RollbackDataRecovery is what the database can be put back from.
type RollbackDataRecovery struct {
	Snapshot *struct {
		DeployID  string `json:"deploy_id"`
		TakenAt   string `json:"taken_at"`
		SizeBytes int64  `json:"size_bytes"`
	} `json:"snapshot"`
	PointInTime *struct {
		SuggestedAt string `json:"suggested_at"`
	} `json:"point_in_time"`
}

// RollbackData calls GET /api/v1/apps/{name}/deploys/{deployId}/rollback-data. With refresh it calls
// POST on .../rollback-data/refresh, which reads the databases first and needs write.
func (c *Client) RollbackData(ctx context.Context, app, deployID string, refresh bool) (RollbackData, error) {
	// ref: af753673e6ca
	path := "/api/v1/apps/" + PathEscape(app) + "/deploys/" + PathEscape(deployID) + "/rollback-data"
	if refresh {
		var out RollbackData
		err := c.do(ctx, http.MethodPost, path+"/refresh", nil, &out)
		return out, err
	}
	return getJSON[RollbackData](ctx, c, path)
}
