package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/jmespath/go-jmespath"
)

// usersOffboardDoc is the one JSON document the command prints. Result is absent when nothing ran.
type usersOffboardDoc struct {
	DryRun   bool                          `json:"dry_run"`
	KeepUser bool                          `json:"keep_user"`
	Plan     apiclient.UserOffboarding     `json:"plan"`
	Result   *apiclient.OffboardUserResult `json:"result,omitempty"`
}

// Words for the codes the server sends; an unknown code is printed as it is.
var usersOffboardWords = map[string]string{
	"last_user":             "this is the last user",
	"last_root":             "nobody else with the root ability could still sign in",
	"team_owner":            "only owner of a team that is in use, hand it over first: teams transfer",
	"own_account":           "this is your own account",
	"scim_managed":          "a directory (SCIM) manages this account and would create it again, remove the person there or use --keep-user",
	"sso_managed":           "single sign-on would create this account again at the next sign-in, remove access there or use --keep-user",
	"pipeline":              "pipeline with privileged steps",
	"database_sql_schedule": "scheduled SQL",
	"database_query_watch":  "query watch",
	"sleep_schedule":        "sleep schedule",
	"auto_promote":          "automatic promotion",
	"app_expiry":            "app expiry",
	"git_connection":        "git connection, check whose account it uses",
	"ssh_key":               "SSH key",
	"oncall_schedule":       "on-call schedule, put someone else on it",
	"instance_invite":       "invite",
	"team_invite":           "team invite",
	"node_join":             "server join command",
	"scheduled_tasks":       "scheduled jobs of apps",
	"event_webhooks":        "event webhooks",
	"shared_tokens":         "tokens without an owner that this person may have copied",
	"node_join_tokens":      "open server join commands, check them under Servers",
	"sign_in":               "block sign-in",
	"mailboxes":             "suspend mailboxes",
	"pending":               "not finished yet",
	"tokens":                "revoke API tokens",
	"sessions":              "end sessions",
	"invites":               "close invites",
	"memberships":           "leave teams",
	"account":               "remove account",
	"nothing_to_do":         "nothing to do",
	"not_run":               "not run",
}

func runUsersOffboard(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8c164b0fd7c1
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "users offboard", "print the plan and the result as one JSON document to stdout and nothing else", stderr)
	var keep, dryRun, yes bool
	fs.BoolVar(&keep, "keep-user", false, "disable the account instead of removing it")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usersOffboardUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	who, ok := requireOneArg(fs, stderr, prog, "users offboard", "user id or email")
	if !ok {
		return exitUsage
	}
	// A query that cannot be read must not hide the result of a run that already happened.
	if of.Query != "" && !strings.HasPrefix(of.Query, fieldsQueryPrefix) {
		if _, err := jmespath.Compile(of.Query); err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--query %q: %s", of.Query, err))
		}
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	id, err := usersOffboardID(ctx, client, who)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	doc := usersOffboardDoc{DryRun: dryRun, KeepUser: keep}
	if doc.Plan, err = client.GetUserOffboarding(ctx, id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read offboarding plan of %q: %w", sanitizeServerText(who), err))
	}

	allowed := doc.Plan.CanRemove || (keep && doc.Plan.CanDisable)
	if dryRun || !allowed {
		if rc := usersOffboardRender(stdout, stderr, of, doc, func() { usersOffboardPrintPlan(stdout, doc) }); rc != exitOK {
			return rc
		}
		if dryRun {
			return exitOK
		}
		_, _ = fmt.Fprintln(stderr, "nothing was changed: fix the blockers first")
		return exitAPIError
	}

	usersOffboardPrintPlan(stderr, doc)
	action := "remove the account"
	if keep {
		action = "disable the account"
	}
	question := fmt.Sprintf("Revoke all access of %s and %s", sanitizeServerText(doc.Plan.User.Email), action)
	if err := confirmAction(os.Stdin, stderr, question, yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	res, err := client.OffboardUser(ctx, id, apiclient.OffboardUserRequest{PlanHash: doc.Plan.PlanHash, KeepUser: keep})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("offboard %q: %w", sanitizeServerText(who), err))
	}
	doc.Result = &res
	if rc := usersOffboardRender(stdout, stderr, of, doc, func() { usersOffboardPrintResult(stdout, res) }); rc != exitOK {
		return rc
	}
	if res.Outcome != "removed" && res.Outcome != "disabled" {
		_, _ = fmt.Fprintln(stderr, "a step failed and the rest was not run: run the command again to review what is left")
		return exitAPIError
	}
	if len(res.PendingMailboxes) > 0 {
		_, _ = fmt.Fprintf(stderr, "not finished: the mail server did not suspend %s, run: mail mailboxes suspend <address>\n", sanitizeServerText(strings.Join(res.PendingMailboxes, ", ")))
		return exitAPIError
	}
	return exitOK
}

func usersOffboardID(ctx context.Context, client *Client, who string) (string, error) {
	if !strings.Contains(who, "@") {
		return who, nil
	}
	users, err := client.ListUsers(ctx)
	if err != nil {
		return "", fmt.Errorf("list users: %w", err)
	}
	i := slices.IndexFunc(users, func(u userResource) bool { return strings.EqualFold(u.Email, who) })
	if i < 0 {
		return "", newValidationError("no user with the email %q that you can see", sanitizeServerText(who))
	}
	return users[i].ID, nil
}

func usersOffboardRender(stdout, stderr io.Writer, of outputFlags, doc usersOffboardDoc, plain func()) int {
	if err := renderResult(stdout, of.Format, of.Query, doc, plain); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func usersOffboardWord(code string) string {
	if w, ok := usersOffboardWords[code]; ok {
		return w
	}
	return sanitizeServerText(code)
}

func usersOffboardTime(t *time.Time) string {
	if t == nil {
		return "never"
	}
	return t.Format("2006-01-02")
}

func usersOffboardPrintPlan(out io.Writer, doc usersOffboardDoc) {
	p := doc.Plan
	state := ""
	if p.User.Disabled {
		state = " (disabled)"
	}
	_, _ = fmt.Fprintf(out, "%s %s%s\n", sanitizeServerText(p.User.Email), sanitizeServerText(p.User.ID), state)

	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		_, _ = fmt.Fprintf(out, "\n%s\n", title)
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		for _, l := range lines {
			_, _ = fmt.Fprintf(tw, "  %s\n", l)
		}
		_ = tw.Flush()
	}

	var blockers, tokens, sessions, teams []string
	for _, b := range p.Blockers {
		if doc.KeepUser && b.RemovalOnly {
			continue
		}
		line := usersOffboardWord(b.Code)
		if name := b.ResourceName; name != "" || b.ResourceID != "" {
			line += " (" + strings.TrimSpace(sanitizeServerText(name+" "+b.ResourceID)) + ")"
		}
		blockers = append(blockers, line)
	}
	for _, t := range p.Tokens {
		tokens = append(tokens, fmt.Sprintf("%s\t%s\tlast used %s\texpires %s", sanitizeServerText(t.Name), sanitizeServerText(t.Kind), usersOffboardTime(t.LastUsedAt), usersOffboardTime(t.ExpiresAt)))
	}
	for _, s := range p.Sessions {
		sessions = append(sessions, fmt.Sprintf("%s\t%s\tlast seen %s", sanitizeServerText(s.Browser), sanitizeServerText(s.Address), s.LastSeenAt.Format("2006-01-02 15:04")))
	}
	for _, m := range p.Memberships {
		name := m.TeamName
		if name == "" {
			name = m.TeamID
		}
		teams = append(teams, fmt.Sprintf("%s\t%s", sanitizeServerText(name), sanitizeServerText(m.Role)))
	}
	mailboxes := make([]string, 0, len(p.Mailboxes))
	for _, m := range p.Mailboxes {
		mailboxes = append(mailboxes, sanitizeServerText(m.Address))
	}
	untracked := make([]string, 0, len(p.NotTracked))
	for _, c := range p.NotTracked {
		untracked = append(untracked, usersOffboardWord(c))
	}
	section("Blocked by:", blockers)
	section("API tokens to revoke:", tokens)
	section("Sessions to end:", sessions)
	section("Open invites to close:", usersOffboardItems(p.Invites))
	section("Teams to leave:", teams)
	section("Mailboxes to suspend:", mailboxes)
	section("Stops working, save it again as another person to keep it:", usersOffboardItems(p.Stops))
	section("Keeps working, check it yourself:", usersOffboardItems(p.Stays))
	section("Cannot tell who set up, check it yourself:", untracked)
	if doc.KeepUser {
		section("The account is kept:", []string{
			"sign-in is refused, tokens, sessions, invites and teams are gone",
			"undo with: users enable " + sanitizeServerText(p.User.ID) + ", it brings back sign-in only",
		})
	}
	_, _ = fmt.Fprintln(out)
}

func usersOffboardItems(items []apiclient.OffboardingItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		name := it.Name
		if name == "" {
			name = it.ID
		}
		target := ""
		if it.Target != "" && it.Target != name {
			target = "on " + it.Target
		}
		out = append(out, fmt.Sprintf("%s\t%s\t%s", sanitizeServerText(name), usersOffboardWord(it.Kind), sanitizeServerText(target)))
	}
	return out
}

func usersOffboardPrintResult(out io.Writer, res apiclient.OffboardUserResult) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STEP\tRESULT\tCOUNT\tDETAIL")
	for _, s := range res.Steps {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", usersOffboardWord(s.Step), usersOffboardWord(s.Status), s.Count, sanitizeServerText(s.Error))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(out, "\n%s: %s\n", sanitizeServerText(res.Email), sanitizeServerText(res.Outcome))
}

func usersOffboardUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s users offboard <user id or email> [--keep-user] [--dry-run] [--yes] [flags]

Shows what a person holds, then after one confirmation blocks their sign-in,
revokes their API tokens, ends their sessions, closes the invites they sent,
removes them from their teams, removes the account and suspends their
mailboxes. It stops at the first step that fails, running it again continues
with what is left.

With --keep-user the account stays, disabled: sign-in is refused and its
tokens, sessions, invites and teams are gone. "users enable" undoes it, but
brings back sign-in only.

Flags:
  --keep-user             disable the account instead of removing it, undo with "users enable"
  --dry-run               print the plan and change nothing
  --yes                   do not ask for confirmation
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                  print the plan and the result as one JSON document to stdout, nothing else
  --output string         output format: json, ndjson, yaml, table, wide, text or name
  --query string          JMESPath expression to filter the result before printing
  -h, --help              show this help

Exit codes: %[5]d the person is blocked, the server refused, a step failed or a
mailbox is not suspended yet, %[6]d no confirmation.
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, exitAPIError, exitValidation)
}

func runUsersEnable(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "users enable", "print the updated user as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usersEnableUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	who, ok := requireOneArg(fs, stderr, prog, "users enable", "user id or email")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	id, err := usersOffboardID(ctx, client, who)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	u, err := client.EnableUser(ctx, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("enable %q: %w", sanitizeServerText(who), err))
	}
	if err := renderResult(stdout, of.Format, of.Query, u, func() {
		_, _ = fmt.Fprintf(stdout, "%s can sign in again. Add them to their teams and create new tokens if they need them.\n", sanitizeServerText(u.Email))
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func usersEnableUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s users enable <user id or email> [flags]

Lets a disabled user sign in again. It lifts only the block: old API tokens,
sessions, invites, team memberships and suspended mailboxes stay as they are.
Refused for an account that a directory (SCIM) or single sign-on manages,
access is decided there.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                  print the updated user as JSON to stdout on success, nothing else
  --output string         output format: json, ndjson, yaml, table, wide, text or name
  --query string          JMESPath expression to filter the result before printing
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
