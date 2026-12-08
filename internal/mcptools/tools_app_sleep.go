package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getAppSleepInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	History bool   `json:"history,omitempty" jsonschema:"return sleep and wake history instead of state"`
	Since   string `json:"since,omitempty" jsonschema:"history window such as 7d"`
}

type getAppSleepOutput struct {
	State   *apiclient.AppSleepResource `json:"state,omitempty"`
	History *apiclient.SleepHistory     `json:"history,omitempty"`
}

type setAppSleepInput struct {
	Name         string `json:"name" jsonschema:"app name"`
	Action       string `json:"action" jsonschema:"enable, disable, now (sleep now) or wake"`
	IdleMinutes  int    `json:"idle_minutes,omitempty" jsonschema:"enable only; server default when unset"`
	HoldRequests *bool  `json:"hold_requests,omitempty" jsonschema:"enable only; a waking request waits for the app"`
	Mode         string `json:"mode,omitempty" jsonschema:"enable only; deep removes containers, nap pauses them"`
	WakingScreen string `json:"waking_screen,omitempty" jsonschema:"enable only; auto, never or always"`
}

func registerAppSleepTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 1bb4e2144b0b
	addTool(server, &mcp.Tool{
		Name:        "get_app_sleep",
		Description: "Sleep when idle for an app: setting, asleep or not, blockers and a suggested idle time; history lists sleeps and wakes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getAppSleepInput) (*mcp.CallToolResult, getAppSleepOutput, error) {
		if in.History {
			h, err := client.GetSleepHistory(ctx, in.Name, in.Since, 0)
			if err != nil {
				return nil, getAppSleepOutput{}, fmt.Errorf("get sleep history for app %q: %w", in.Name, err)
			}
			return nil, getAppSleepOutput{History: &h}, nil
		}
		st, err := client.GetAppSleepWithSuggestion(ctx, in.Name)
		if err != nil {
			return nil, getAppSleepOutput{}, fmt.Errorf("get sleep state for app %q: %w", in.Name, err)
		}
		return nil, getAppSleepOutput{State: &st}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_app_sleep",
		Description: "Turn sleep when idle on or off for an app, put it to sleep now, or wake it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setAppSleepInput) (*mcp.CallToolResult, apiclient.AppSleepResource, error) {
		out, err := applyAppSleep(ctx, client, in)
		if err != nil {
			return nil, apiclient.AppSleepResource{}, fmt.Errorf("sleep %s for app %q: %w", in.Action, in.Name, err)
		}
		return nil, out, nil
	})
}

func applyAppSleep(ctx context.Context, client *apiclient.Client, in setAppSleepInput) (apiclient.AppSleepResource, error) {
	switch in.Action {
	case "enable":
		minutes := in.IdleMinutes
		if minutes <= 0 {
			cur, err := client.GetAppSleep(ctx, in.Name)
			if err != nil {
				return apiclient.AppSleepResource{}, err
			}
			minutes = cur.IdleLimits.DefaultMinutes
		}
		return client.EnableAppSleep(ctx, in.Name, minutes, apiclient.SleepEnableOptions{
			HoldRequests: in.HoldRequests, Mode: in.Mode, WakingScreen: in.WakingScreen,
		})
	case "disable":
		return client.SetAppSleep(ctx, in.Name, 0)
	case "now":
		return client.SleepAppNow(ctx, in.Name)
	case "wake":
		return client.WakeApp(ctx, in.Name)
	}
	return apiclient.AppSleepResource{}, fmt.Errorf("unknown action %q: use enable, disable, now or wake", in.Action)
}
