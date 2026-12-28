package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type cliAgent struct {
	ID                   string    `json:"id"`
	OwnerUserID          string    `json:"owner_user_id"`
	Name                 string    `json:"name"`
	ClientKind           string    `json:"client_kind"`
	Status               string    `json:"status"`
	Abilities            []string  `json:"abilities"`
	EffectiveAbilities   []string  `json:"effective_abilities"`
	ProductionRequested  bool      `json:"production_requested"`
	ProductionApprovedBy string    `json:"production_approved_by,omitempty"`
	ExpiresAt            time.Time `json:"expires_at"`
	Apps                 []string  `json:"apps,omitempty"`
}

type cliAgentList struct {
	Agents           []cliAgent `json:"agents"`
	UnenrolledTokens []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		AgentName string `json:"agent_name"`
	} `json:"unenrolled_tokens"`
}

type cliAgentToken struct {
	Agent cliAgent `json:"agent"`
	Token string   `json:"token"`
}

func agentsIdentityUsage(prog string) string {
	// ref: 1690ea285af4
	return fmt.Sprintf(`  %[1]s agents login --name NAME --client KIND [--description TEXT] [--ability read]... [--api-url URL] [--profile P] [--print-token] [--json]
  %[1]s agents list
  %[1]s agents show <id>
  %[1]s agents create --name NAME --client KIND [--ability read]... [--days N|--hours N] [--app NAME]... [--production]
  %[1]s agents token <id>
  %[1]s agents suspend|resume|revoke <id>
  %[1]s agents production approve|remove <id>
  %[1]s agents budget <id> [--max-deploys N] [--max-deletes N]

agents login is run by the AI agent: it prints a link and code, a person signed in to the dashboard
approves it and picks the abilities, and the agent token is saved under profile agent-<name>.
Agent identities are managed with a signed-in session (--username, --password), never an API token.
The token printed by create and token is shown once. Do not paste it into prompts, chat or files in a repository.
--hours and --app make a task pass: the agent expires after that many hours and can change only those apps.
Production reach must be approved by an admin other than the agent's owner.
`, prog)
}

func runAgentsIdentity(prog, sub string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, usernameP, passwordP, apiURLP, profileP, jsonOutP, outputP, queryP := sessionFlagSet(prog, "agents "+sub, "print the result as JSON", stderr)
	name := fs.String("name", "", "agent name")
	client := fs.String("client", "", "client kind: claude-code, codex, cursor, grok, vscode, windsurf or other")
	description := fs.String("description", "", "what the agent is for")
	days := fs.Int("days", 0, "lifetime in days (server default when omitted)")
	production := fs.Bool("production", false, "request production reach")
	hours := fs.Int("hours", 0, "lifetime in hours, instead of --days")
	var abilities, apps repeatedFlag
	fs.Var(&apps, "app", "limit changes to this app, repeatable")
	fs.Var(&abilities, "ability", "ability to grant, repeatable: read, read:sensitive, write, deploy (default read)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, agentsUsage(prog)) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, ferr := resolveOutputFormat(*jsonOutP, *outputP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryP}
	method, path, body, err := agentsIdentityRequest(sub, fs.Args(), map[string]any{
		"name": *name, "client_kind": *client, "description": *description,
		"abilities": []string(abilities), "expires_in_days": *days, "production": *production,
		"expires_in_hours": *hours, "apps": []string(apps),
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n\n", prog, err)
		fs.Usage()
		return exitUsage
	}
	ctx := context.Background()
	sc, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLP, *profileP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, err)
	}
	fail := func(err error) int {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("agents %s: %w", sub, err))
	}
	switch sub {
	case "list":
		var out cliAgentList
		if err := sc.do(ctx, method, path, body, &out); err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, out, func() {
			for _, a := range out.Agents {
				writeAgentLine(stdout, a)
			}
			for _, t := range out.UnenrolledTokens {
				_, _ = fmt.Fprintf(stdout, "unenrolled agent token %s (%s, agent %s): create an agent identity and revoke it\n", t.ID, t.Name, t.AgentName)
			}
		})
	case "create", "token":
		var out cliAgentToken
		if err := sc.do(ctx, method, path, body, &out); err != nil {
			return fail(err)
		}
		// An older server ignores apps and would hand back an unlimited agent.
		if sub == "create" && len(apps) > 0 && len(out.Agent.Apps) == 0 {
			return fail(fmt.Errorf("the server did not apply --app: revoke agent %s and upgrade the control plane", out.Agent.ID))
		}
		return writeResult(stdout, stderr, of, out, func() {
			writeAgentLine(stdout, out.Agent)
			_, _ = fmt.Fprintf(stdout, "token (shown once): %s\n", out.Token)
		})
	default:
		var out cliAgent
		if err := sc.do(ctx, method, path, body, &out); err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, out, func() { writeAgentLine(stdout, out) })
	}
}

func writeAgentLine(w io.Writer, a cliAgent) {
	reach := "no production"
	if a.ProductionApprovedBy != "" {
		reach = "production approved"
	} else if a.ProductionRequested {
		reach = "production awaiting a second admin"
	}
	if len(a.Apps) > 0 {
		reach += "  apps " + strings.Join(a.Apps, ",")
	}
	_, _ = fmt.Fprintf(w, "%s  %s  %s  %s  expires %s  abilities %s  %s\n", a.ID, a.Name, a.ClientKind, a.Status,
		a.ExpiresAt.Format("2006-01-02 15:04Z07:00"), strings.Join(a.EffectiveAbilities, ","), reach)
}

func agentsIdentityRequest(sub string, rest []string, create map[string]any) (method, path string, body any, err error) {
	const base = "/api/v1/agents"
	switch sub {
	case "list", "create":
		if len(rest) != 0 {
			return "", "", nil, fmt.Errorf("agents %s takes no arguments", sub)
		}
		if sub == "list" {
			return http.MethodGet, base, nil, nil
		}
		if create["name"] == "" || create["client_kind"] == "" {
			return "", "", nil, errors.New("agents create requires --name and --client")
		}
		return http.MethodPost, base, create, nil
	case "production":
		if len(rest) != 2 || (rest[0] != "approve" && rest[0] != "remove") {
			return "", "", nil, errors.New("usage: agents production approve|remove <id>")
		}
		return http.MethodPost, fmt.Sprintf("/api/v1/agents/%s/production", pathEscape(rest[1])), map[string]bool{"approved": rest[0] == "approve"}, nil
	}
	if len(rest) != 1 {
		return "", "", nil, fmt.Errorf("agents %s requires an agent id", sub)
	}
	id := pathEscape(rest[0])
	switch sub {
	case "show":
		return http.MethodGet, fmt.Sprintf("/api/v1/agents/%s", id), nil, nil
	case "suspend":
		return http.MethodPost, fmt.Sprintf("/api/v1/agents/%s/suspend", id), nil, nil
	case "resume":
		return http.MethodPost, fmt.Sprintf("/api/v1/agents/%s/resume", id), nil, nil
	case "revoke":
		return http.MethodPost, fmt.Sprintf("/api/v1/agents/%s/revoke", id), nil, nil
	case "token":
		return http.MethodPost, fmt.Sprintf("/api/v1/agents/%s/token", id), nil, nil
	}
	return "", "", nil, fmt.Errorf("agents %s is not an identity action", sub)
}
