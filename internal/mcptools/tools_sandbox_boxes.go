package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type sandboxReadInput struct {
	View    string `json:"view" jsonschema:"boxes, plan, templates, snapshots or logs"`
	Account string `json:"account,omitempty" jsonschema:"optional for boxes if only one"`
	Box     string `json:"box,omitempty"`
	Tail    int    `json:"tail,omitempty"`
}

type sandboxManageInput struct {
	Action         string `json:"action" jsonschema:"create, fork, exec, pause, resume or delete"`
	Account        string `json:"account"`
	Box            string `json:"box,omitempty"`
	Name           string `json:"name,omitempty" jsonschema:"new box"`
	TemplateID     string `json:"template_id,omitempty"`
	SnapshotID     string `json:"snapshot_id,omitempty"`
	TTLSeconds     int    `json:"ttl_seconds,omitempty" jsonschema:"delete after, 60 to 86400"`
	Command        string `json:"command,omitempty" jsonschema:"never include secrets"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

type sandboxListResult struct {
	Accounts []apiclient.SandboxAccount `json:"accounts"`
	Boxes    []apiclient.SandboxBox     `json:"boxes"`
	Limit    int                        `json:"limit"`
}

type sandboxDeleteResult struct {
	Deleted string `json:"deleted"`
}

// registerSandboxBoxTools registers the Beta sandbox box tools. Neither sends
// a confirm value, so an agent reaches only boxes created here. No port tool.
func registerSandboxBoxTools(server *mcp.Server, client *apiclient.Client) {
	// ref: b679130642af
	addTool(server, &mcp.Tool{
		Name:        "get_sandbox",
		Description: "Beta: read InstaBox sandboxes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sandboxReadInput) (*mcp.CallToolResult, any, error) {
		out, err := readSandbox(ctx, client, in)
		if err != nil {
			return nil, nil, fmt.Errorf("get sandbox %s: %w", in.View, err)
		}
		return nil, out, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "manage_sandbox",
		Description: "Beta: boxes created here. create and fork cost money; boxes self-delete. exec runs a shell command. delete removes the disk.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sandboxManageInput) (*mcp.CallToolResult, any, error) {
		out, err := manageSandbox(ctx, client, in)
		if err != nil {
			return nil, nil, fmt.Errorf("%s sandbox box: %w", in.Action, err)
		}
		return nil, out, nil
	})
}

func readSandbox(ctx context.Context, client *apiclient.Client, in sandboxReadInput) (any, error) {
	switch in.View {
	case "boxes":
		return listSandboxBoxes(ctx, client, in.Account)
	case "plan":
		return client.GetSandboxPlan(ctx, in.Account)
	case "templates":
		return client.ListSandboxTemplates(ctx, in.Account)
	case "snapshots":
		return client.ListSandboxSnapshots(ctx, in.Account)
	case "logs":
		if in.Box == "" {
			return nil, errors.New("box is required")
		}
		logs, err := client.GetSandboxBoxLogs(ctx, in.Account, in.Box, in.Tail, "")
		logs.Console = secretmask.RedactText(logs.Console)
		return logs, err
	}
	return nil, errors.New("unknown view: use boxes, plan, templates, snapshots or logs")
}

func listSandboxBoxes(ctx context.Context, client *apiclient.Client, id string) (sandboxListResult, error) {
	out := sandboxListResult{Accounts: []apiclient.SandboxAccount{}, Boxes: []apiclient.SandboxBox{}}
	accounts, err := client.ListSandboxAccounts(ctx)
	if err != nil {
		return out, fmt.Errorf("list sandbox accounts: %w", err)
	}
	out.Accounts = append(out.Accounts, accounts.Accounts...)
	if id == "" && len(accounts.Accounts) == 1 {
		id = accounts.Accounts[0].ID
	}
	if id == "" {
		return out, nil
	}
	boxes, err := client.ListSandboxBoxes(ctx, id)
	if err != nil {
		return out, fmt.Errorf("list sandbox boxes: %w", err)
	}
	out.Boxes, out.Limit = append(out.Boxes, boxes.Boxes...), boxes.Limit
	return out, nil
}

func manageSandbox(ctx context.Context, client *apiclient.Client, in sandboxManageInput) (any, error) {
	if in.Action != "create" && in.Box == "" {
		return nil, errors.New("box is required")
	}
	switch in.Action {
	case "create":
		switch {
		case in.SnapshotID != "" && in.TemplateID != "":
			return nil, errors.New("give template_id or snapshot_id, not both")
		case in.SnapshotID != "":
			return client.CreateSandboxBoxFromSnapshot(ctx, in.Account, in.Name, in.SnapshotID, in.TTLSeconds)
		}
		return client.CreateSandboxBox(ctx, in.Account, in.Name, in.TemplateID, in.TTLSeconds)
	case "fork":
		return client.ForkSandboxBox(ctx, in.Account, in.Box, in.Name, in.TTLSeconds, "")
	case "exec":
		res, err := client.ExecSandboxBox(ctx, in.Account, in.Box, in.Command, in.TimeoutSeconds, "")
		res.Stdout, res.Stderr = secretmask.RedactText(res.Stdout), secretmask.RedactText(res.Stderr)
		return res, err
	case "pause":
		return client.PauseSandboxBox(ctx, in.Account, in.Box, "")
	case "resume":
		return client.ResumeSandboxBox(ctx, in.Account, in.Box, "")
	case "delete":
		return sandboxDeleteResult{Deleted: in.Box}, client.DeleteSandboxBox(ctx, in.Account, in.Box, "")
	}
	return nil, errors.New("unknown action: use create, fork, exec, pause, resume or delete")
}
