package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type createScheduledTaskInput struct {
	Name           string   `json:"name" jsonschema:"app name"`
	JobName        string   `json:"job_name,omitempty"`
	Command        []string `json:"command" jsonschema:"argv run in the app; no secrets"`
	Schedule       string   `json:"schedule" jsonschema:"cron expression"`
	Timezone       string   `json:"timezone,omitempty"`
	Mode           string   `json:"mode,omitempty" jsonschema:"fresh or exec"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	Enabled        *bool    `json:"enabled,omitempty" jsonschema:"default true"`
	Confirm        string   `json:"confirm" jsonschema:"must equal name"`
}

type updateScheduledTaskInput struct {
	Name           string   `json:"name" jsonschema:"app name"`
	ID             string   `json:"id" jsonschema:"scheduled task id"`
	JobName        string   `json:"job_name,omitempty"`
	Command        []string `json:"command,omitempty" jsonschema:"argv run in the app; no secrets"`
	Schedule       string   `json:"schedule,omitempty" jsonschema:"cron expression"`
	Timezone       string   `json:"timezone,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	Enabled        *bool    `json:"enabled,omitempty" jsonschema:"false pauses the job"`
	Confirm        string   `json:"confirm" jsonschema:"must equal name"`
}

func registerJobAuthoringTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 292d652cb6cc
	addTool(server, &mcp.Tool{
		Name:        "add_scheduled_task",
		Description: "Create a cron job that runs a command in an app. Show the user the command and schedule first. Needs confirm equal to the app name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createScheduledTaskInput) (*mcp.CallToolResult, apiclient.ScheduledTaskResource, error) {
		if err := requireConfirm("add_scheduled_task", "name", in.Name, in.Confirm); err != nil {
			return nil, apiclient.ScheduledTaskResource{}, err
		}
		if len(in.Command) == 0 || in.Schedule == "" {
			return nil, apiclient.ScheduledTaskResource{}, errors.New("add_scheduled_task: command and schedule are required")
		}
		task, err := client.CreateScheduledTask(ctx, in.Name, apiclient.ScheduledTaskRequest{
			Name: in.JobName, Command: in.Command, Schedule: in.Schedule, Timezone: in.Timezone, Mode: in.Mode,
			TimeoutSeconds: in.TimeoutSeconds, Enabled: in.Enabled == nil || *in.Enabled,
		})
		if err != nil {
			return nil, apiclient.ScheduledTaskResource{}, fmt.Errorf("create scheduled task for app %q: %w", in.Name, err)
		}
		return nil, task, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "update_scheduled_task",
		Description: "Edit, enable or disable a scheduled task; omitted fields are kept. Needs confirm equal to the app name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in updateScheduledTaskInput) (*mcp.CallToolResult, apiclient.ScheduledTaskResource, error) {
		if err := requireConfirm("update_scheduled_task", "name", in.Name, in.Confirm); err != nil {
			return nil, apiclient.ScheduledTaskResource{}, err
		}
		cur, err := client.GetScheduledTask(ctx, in.Name, in.ID)
		if err != nil {
			return nil, apiclient.ScheduledTaskResource{}, fmt.Errorf("get scheduled task %q for app %q: %w", in.ID, in.Name, err)
		}
		// The route replaces these four, so unchanged values are sent back.
		req := apiclient.ScheduledTaskRequest{
			Command: cur.Command, Schedule: cur.Schedule, Enabled: cur.Enabled, ConcurrencyPolicy: cur.ConcurrencyPolicy,
			Name: in.JobName, Timezone: in.Timezone, TimeoutSeconds: in.TimeoutSeconds,
		}
		if len(in.Command) > 0 {
			req.Command = in.Command
		}
		if in.Schedule != "" {
			req.Schedule = in.Schedule
		}
		if in.Enabled != nil {
			req.Enabled = *in.Enabled
		}
		task, err := client.UpdateScheduledTask(ctx, in.Name, in.ID, req)
		if err != nil {
			return nil, apiclient.ScheduledTaskResource{}, fmt.Errorf("update scheduled task %q for app %q: %w", in.ID, in.Name, err)
		}
		// Output of an earlier run can print secrets.
		task.LastRunOutput = ""
		return nil, task, nil
	})
}
