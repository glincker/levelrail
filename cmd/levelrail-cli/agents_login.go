package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// agentLoginPendingLine is the one JSON line --json prints before waiting, so the agent can relay the link.
type agentLoginPendingLine struct {
	Event           string    `json:"event"`
	VerificationURL string    `json:"verification_url"`
	UserCode        string    `json:"user_code"`
	ExpiresIn       int       `json:"expires_in"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// agentsLoginUsage lists every flag of agents login.
func agentsLoginUsage(prog string) string {
	return fmt.Sprintf(`Usage: %s agents login --name NAME --client KIND [flags]

Flags:
  --name         agent name shown to the approver
  --client       client kind: claude-code, codex, cursor, grok, vscode, windsurf or other
  --description  what the agent is for
  --ability      ability to ask for, repeatable: read, read:sensitive, write, deploy
  --api-url      control plane base URL
  --profile      credentials profile to save the agent token under
  --print-token  print the token value (default: only save it)
  --json         print one JSON line with the approval link first, then the agent as JSON
`, prog)
}

// runAgentsLogin asks the server for an AI agent identity and waits until a person approves it.
// The token lands in its own profile, so the agent never borrows a human login.
func runAgentsLogin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 982b285b68d3
	fs := flag.NewFlagSet(prog+" agents login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "agent name shown to the approver")
	client := fs.String("client", "", "client kind: claude-code, codex, cursor, grok, vscode, windsurf or other")
	description := fs.String("description", "", "what the agent is for")
	apiURLFlag := fs.String("api-url", "", "control plane base URL")
	profileFlag := fs.String("profile", "", `credentials profile to save the agent token under (default "agent-<name>")`)
	jsonOut := fs.Bool("json", false, "print one JSON line with the approval link first, then the agent as JSON")
	printToken := fs.Bool("print-token", false, "print the token value (default: only save it)")
	var abilities repeatedFlag
	fs.Var(&abilities, "ability", "ability to ask for, repeatable: read, read:sensitive, write, deploy (the approver decides)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, agentsLoginUsage(prog)+"\n"+agentsUsage(prog)) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *name == "" || *client == "" || fs.NArg() != 0 {
		_, _ = fmt.Fprintf(stderr, "%s: agents login requires --name and --client\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	profileName := *profileFlag
	if profileName == "" {
		profileName = agentProfileName(*name)
	}
	if err := validateProfileName(profileName); err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	apiURL := resolveAPIURL(*apiURLFlag, lookupEnv, prog, profileName)
	serverInfo, err := checkLoginServer(prog, profileName, apiURL, false, stderr)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	ctx := context.Background()
	c := NewClient(apiURL, "")
	started, err := c.StartAgentSignIn(ctx, apiclient.AgentSignInStartRequest{
		Name: *name, ClientKind: *client, Description: *description, Abilities: []string(abilities),
	})
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("start agent sign-in: %w", err))
	}
	link := started.VerificationURIComplete
	expiresAt := time.Now().UTC().Add(time.Duration(started.ExpiresIn) * time.Second)
	if *jsonOut {
		b, err := json.Marshal(agentLoginPendingLine{Event: "agent_sign_in_pending", VerificationURL: link, UserCode: started.UserCode, ExpiresIn: started.ExpiresIn, ExpiresAt: expiresAt})
		if err != nil {
			return reportError(stdout, stderr, true, err)
		}
		_, _ = fmt.Fprintf(stdout, "%s\n", escapeC1(b))
	}
	_, _ = fmt.Fprintf(stderr, "Ask a person signed in to the dashboard to open:\n\n  %s\n\nand check the code %s, then choose what this agent may do.\nThe request expires in %d minutes. Waiting for approval...\n", link, started.UserCode, (started.ExpiresIn+59)/60)

	got, err := pollAgentSignIn(ctx, c, started, time.Sleep)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	creds := withServerPin(credentials{APIURL: apiURL, Token: got.Token, TokenExpiresAt: expiryString(&got.Agent.ExpiresAt)}, serverInfo)
	if err := writeCredentialsFile(prog, profileName, creds); err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("save credentials: %w", err))
	}
	shown := got
	if !*printToken {
		shown.Token = ""
	}
	format := outputTable
	if *jsonOut {
		format = outputJSON
	}
	if err := renderResult(stdout, format, "", shown, func() {
		_, _ = fmt.Fprintf(stdout, "agent %s (%s) approved, abilities %s, expires %s\n", got.Agent.Name, got.Agent.ID,
			strings.Join(got.Agent.EffectiveAbilities, ","), got.Agent.ExpiresAt.Format("2006-01-02"))
		_, _ = fmt.Fprintf(stdout, "token saved under profile %q; use --profile %s\n", profileName, profileName)
		if *printToken {
			_, _ = fmt.Fprintf(stdout, "token value (shown once, not recoverable again): %s\n", got.Token)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// agentProfileName keeps each agent's token apart from human logins.
func agentProfileName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return "agent-" + strings.Trim(b.String(), "-")
}

// pollAgentSignIn waits for the decision, honouring slow_down; sleep is injected for tests.
func pollAgentSignIn(ctx context.Context, c *Client, started deviceStartResponse, sleep func(time.Duration)) (apiclient.AgentSignInResult, error) {
	interval := time.Duration(started.Interval) * time.Second
	if interval <= 0 {
		interval = defaultDevicePollInterval
	}
	deadline := time.Now().Add(time.Duration(started.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		sleep(interval)
		got, err := c.PollAgentSignIn(ctx, started.DeviceCode)
		if err == nil {
			return got, nil
		}
		var apiErr *apiError
		if !errors.As(err, &apiErr) {
			return apiclient.AgentSignInResult{}, fmt.Errorf("poll agent sign-in: %w", err)
		}
		switch apiErr.Message {
		case "authorization_pending":
		case "slow_down":
			interval *= 2
		case "access_denied":
			return apiclient.AgentSignInResult{}, errors.New("the agent sign-in was denied")
		case "expired_token":
			return apiclient.AgentSignInResult{}, errors.New(`the agent sign-in request expired, run "agents login" again`)
		default:
			return apiclient.AgentSignInResult{}, fmt.Errorf("poll agent sign-in: %w", err)
		}
	}
	return apiclient.AgentSignInResult{}, errors.New(`the agent sign-in request expired, run "agents login" again`)
}
