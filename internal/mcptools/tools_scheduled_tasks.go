package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerScheduledTaskTools registers task reads and "run now". Deleting stays
// in the CLI and dashboard; running is confirm-gated.
func registerScheduledTaskTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_scheduled_tasks",
		Description: "List an app's scheduled tasks: command, cron, enabled, last run (status, exit code, consecutive failures).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, []apiclient.ScheduledTaskResource, error) {
		tasks, err := client.ListScheduledTasks(ctx, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("list scheduled tasks for app %q: %w", in.Name, err)
		}
		return nil, tasks, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_scheduled_task",
		Description: "One scheduled task: command, cron, latest run; runs adds history.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in scheduledTaskInput) (*mcp.CallToolResult, scheduledTaskOutput, error) {
		task, err := client.GetScheduledTask(ctx, in.Name, in.ID)
		if err != nil {
			return nil, scheduledTaskOutput{}, fmt.Errorf("get scheduled task %q for app %q: %w", in.ID, in.Name, err)
		}
		out := scheduledTaskOutput{ScheduledTaskResource: task}
		if in.Runs <= 0 {
			return nil, out, nil
		}
		runs, err := client.ListJobRuns(ctx, in.Name, in.ID, "", min(in.Runs, maxTaskRuns))
		if err != nil {
			return nil, scheduledTaskOutput{}, fmt.Errorf("list runs of task %q for app %q: %w", in.ID, in.Name, err)
		}
		for _, r := range runs {
			out.Runs = append(out.Runs, taskRun{ID: r.ID, Trigger: r.Trigger, Status: r.Status, StartedAt: r.StartedAt, ExitCode: r.ExitCode, DurationMS: r.DurationMS, Message: r.Message})
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "run_scheduled_task",
		Description: "Run a scheduled task now; poll get_scheduled_task for the result.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in runScheduledTaskInput) (*mcp.CallToolResult, apiclient.ScheduledTaskResource, error) {
		task, err := client.RunScheduledTask(ctx, in.Name, in.ID)
		if err != nil {
			return nil, apiclient.ScheduledTaskResource{}, fmt.Errorf("run scheduled task %q for app %q: %w", in.ID, in.Name, err)
		}
		// Output of an earlier run can print secrets.
		task.LastRunOutput = ""
		return nil, task, nil
	})
}

type runScheduledTaskInput struct {
	Name string `json:"name" jsonschema:"the app's name that owns the task"`
	ID   string `json:"id"`
}

// maxTaskRuns bounds one history answer so it cannot flood the agent's context.
const maxTaskRuns = 50

// taskRun leaves out run output, which can print secrets.
type taskRun struct {
	ID         string    `json:"id"`
	Trigger    string    `json:"trigger"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"started_at"`
	ExitCode   *int      `json:"exit_code,omitempty"`
	DurationMS int64     `json:"duration_ms"`
	Message    string    `json:"message,omitempty"`
}

type scheduledTaskOutput struct {
	apiclient.ScheduledTaskResource
	Runs []taskRun `json:"runs,omitempty"`
}

type scheduledTaskInput struct {
	Name string `json:"name" jsonschema:"the app's name that owns the task"`
	ID   string `json:"id" jsonschema:"the scheduled task's id"`
	Runs int    `json:"runs,omitempty" jsonschema:"max 50"`
}
