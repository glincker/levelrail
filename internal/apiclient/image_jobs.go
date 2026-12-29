package apiclient

import (
	"context"
	"net/http"
)

// ImageJobRequest is the body of POST /api/v1/projects/{id}/image-jobs.
type ImageJobRequest struct {
	Image string `json:"image"`
	// Command is an exact argv that replaces the entrypoint and command of the image.
	Command            []string          `json:"command,omitempty"`
	EnvironmentID      string            `json:"environment_id,omitempty"`
	Env                map[string]string `json:"env,omitempty"`
	Secrets            map[string]string `json:"secrets,omitempty"`
	MemoryLimitMB      int               `json:"memory_limit_mb,omitempty"`
	CPULimitMillis     int               `json:"cpu_limit_millis,omitempty"`
	TimeoutSeconds     int               `json:"timeout_seconds,omitempty"`
	RegistryCredential string            `json:"registry_credential,omitempty"`
}

// ImageJob is one run of an image in a project, without an app.
type ImageJob struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	EnvironmentID string `json:"environment_id,omitempty"`
	Image         string `json:"image"`
	ImageRef      string `json:"image_ref"`
	Command       string `json:"command,omitempty"`
	// CommandWithheld means this token may not read the command.
	CommandWithheld bool     `json:"command_withheld,omitempty"`
	EnvNames        []string `json:"env_names"`
	MemoryLimitMB   int      `json:"memory_limit_mb"`
	CPULimitMillis  int      `json:"cpu_limit_millis"`
	TimeoutSeconds  int      `json:"timeout_seconds"`
	Status          string   `json:"status"`
	Reason          string   `json:"reason,omitempty"`
	ExitCode        *int     `json:"exit_code,omitempty"`
	Output          string   `json:"output,omitempty"`
	// OutputStart is how many bytes of output came before Output, because only the end is kept.
	OutputStart int64 `json:"output_start,omitempty"`
	// OutputWithheld means there is output this token may not read (it lacks read_sensitive).
	OutputWithheld bool   `json:"output_withheld,omitempty"`
	CreatedBy      string `json:"created_by,omitempty"`
	CreatedAt      string `json:"created_at"`
	StartedAt      string `json:"started_at,omitempty"`
	FinishedAt     string `json:"finished_at,omitempty"`
}

func imageJobsPath(project string) string {
	// ref: a08031091889
	return "/api/v1/projects/" + PathEscape(project) + "/image-jobs"
}

// StartImageJob calls POST /api/v1/projects/{id}/image-jobs. project is an id or a name.
func (c *Client) StartImageJob(ctx context.Context, project string, req ImageJobRequest) (ImageJob, error) {
	var out ImageJob
	err := c.do(ctx, http.MethodPost, imageJobsPath(project), req, &out)
	return out, err
}

// ListImageJobs calls GET /api/v1/projects/{id}/image-jobs.
func (c *Client) ListImageJobs(ctx context.Context, project string) ([]ImageJob, error) {
	return getJSON[[]ImageJob](ctx, c, imageJobsPath(project))
}

// GetImageJob calls GET /api/v1/projects/{id}/image-jobs/{jobId}.
func (c *Client) GetImageJob(ctx context.Context, project, id string) (ImageJob, error) {
	return getJSON[ImageJob](ctx, c, imageJobsPath(project)+"/"+PathEscape(id))
}

// CancelImageJob calls POST /api/v1/projects/{id}/image-jobs/{jobId}/cancel.
func (c *Client) CancelImageJob(ctx context.Context, project, id string) (ImageJob, error) {
	var out ImageJob
	err := c.do(ctx, http.MethodPost, imageJobsPath(project)+"/"+PathEscape(id)+"/cancel", nil, &out)
	return out, err
}
