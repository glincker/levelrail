package mcptools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Env vars bounding one wait_for_deploy call, in seconds.
const (
	EnvWaitWindow   = "APP_MCP_WAIT_WINDOW_SECONDS"
	EnvWaitInterval = "APP_MCP_WAIT_POLL_SECONDS"

	defaultWaitWindow   = 55 * time.Second
	defaultWaitInterval = 2 * time.Second

	deployOutcomeFailed = "failed"
	// deployStillRunning: the server could not be read, so the deploy's state is unknown.
	deployStillRunning = "still_running"
)

func envSeconds(key string, def time.Duration) time.Duration {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return def
}

type waitForDeployInput struct {
	Name           string `json:"name" jsonschema:"app name"`
	DeployID       string `json:"deploy_id,omitempty" jsonschema:"deploy attempt id, or latest (default), resolved once"`
	MaxWaitSeconds int    `json:"max_wait_seconds,omitempty" jsonschema:"max block seconds (default 55)"`
}

type waitForDeployOutput struct {
	Status    string                          `json:"status" jsonschema:"in_progress, still_running (server unreachable), healthy, failed, canceled, superseded or blocked"`
	PollAgain bool                            `json:"poll_again" jsonschema:"true when the deploy is still running: call again with the same deploy_id"`
	DeployID  string                          `json:"deploy_id"`
	App       string                          `json:"app"`
	WebURL    string                          `json:"web_url,omitempty" jsonschema:"dashboard page"`
	Failure   *apiclient.DeployFailure        `json:"failure,omitempty"`
	Diagnosis *compactDiagnosis               `json:"diagnosis,omitempty"`
	Deploy    apiclient.DeployAttemptResource `json:"deploy"`
}

// waitDeploy blocks up to the env-bounded window (or maxSeconds if smaller)
// and returns the settled or still-running deploy, with a diagnosis on failure.
func waitDeploy(ctx context.Context, client *apiclient.Client, name, deployID string, maxSeconds int) (waitForDeployOutput, error) {
	limit := envSeconds(EnvWaitWindow, defaultWaitWindow)
	if maxSeconds > 0 && time.Duration(maxSeconds)*time.Second < limit {
		limit = time.Duration(maxSeconds) * time.Second
	}
	interval := envSeconds(EnvWaitInterval, defaultWaitInterval)
	deadline := time.Now().Add(limit)
	var res apiclient.WaitResult
	for {
		var err error
		res, err = client.WaitForDeploy(ctx, name, deployID, apiclient.WaitOptions{Interval: interval, Window: time.Until(deadline), Progress: deployProgress(ctx)})
		if err == nil {
			break
		}
		if ctx.Err() != nil || !transientWaitError(err) {
			return waitForDeployOutput{}, err
		}
		// WaitForDeploy gives up when its very first read fails, so retry that here.
		if time.Until(deadline) <= interval {
			return waitForDeployOutput{Status: deployStillRunning, PollAgain: true, DeployID: deployID, App: name, WebURL: apiclient.AppWebURL(client.PublicURL(ctx), name)}, nil
		}
		select {
		case <-ctx.Done():
			return waitForDeployOutput{}, ctx.Err()
		case <-time.After(interval):
		}
	}
	status := res.Deploy.Outcome
	if !res.Done {
		status = apiclient.DeployOutcomeInProgress
	}
	out := waitForDeployOutput{
		Status: status, PollAgain: !res.Done, DeployID: res.Deploy.ID, App: res.Deploy.ServiceName,
		Failure: res.Deploy.Failure, Deploy: res.Deploy,
		WebURL: apiclient.DeployWebURL(client.PublicURL(ctx), res.Deploy.ID),
	}
	if status == deployOutcomeFailed {
		out.Diagnosis = buildDiagnosis(ctx, client, name, res.Deploy.ID, res.Deploy.Failure)
	}
	return out, nil
}

// transientWaitError is a dropped connection or a gateway answering for a restarting server.
func transientWaitError(err error) bool {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr) || errors.Is(err, io.ErrUnexpectedEOF)
}

func registerWaitDeployTool(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "wait_for_deploy",
		Description: "Wait about 55s for a deploy to finish and report the outcome; in_progress means call again.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in waitForDeployInput) (*mcp.CallToolResult, waitForDeployOutput, error) {
		out, err := waitDeploy(ctx, client, in.Name, in.DeployID, in.MaxWaitSeconds)
		if err != nil {
			return nil, waitForDeployOutput{}, fmt.Errorf("wait for deploy of app %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
