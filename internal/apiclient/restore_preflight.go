package apiclient

import "time"

// RestorePreflightRequest is the body of POST /api/v1/setup/restore-preflight.
// Every field is used for that one request and never stored by the server.
type RestorePreflightRequest struct {
	SetupToken      string `json:"setup_token"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	Prefix          string `json:"prefix"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"` //nolint:gosec // request field, never persisted
	PathStyle       bool   `json:"path_style"`
	Identity        string `json:"identity"`
}

// RestorePreflightSnapshot is one restorable control plane backup.
type RestorePreflightSnapshot struct {
	Key           string    `json:"key"`
	InstallID     string    `json:"install_id"`
	CreatedAt     time.Time `json:"created_at"`
	AgeSeconds    int64     `json:"age_seconds"`
	SizeBytes     int64     `json:"size_bytes"`
	Schema        string    `json:"schema"`
	SchemaVersion int       `json:"schema_version"`
}

// RestorePreflightResult is the preflight answer.
type RestorePreflightResult struct {
	Total           int                        `json:"total"`
	Snapshots       []RestorePreflightSnapshot `json:"snapshots"`
	SupportedSchema int                        `json:"supported_schema"`
	KeyCheck        string                     `json:"key_check"`
	Truncated       bool                       `json:"truncated"`
	Command         string                     `json:"command"`
}

// ref: 83c57f09dee3
