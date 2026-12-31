package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/compose"
)

// stepUpSessionOnlyCode is the server code for a token that has no owner to verify.
const stepUpSessionOnlyCode = "step_up_session_only"

const stepUpFlagHelp = "ask for your password (no echo) and send it as a step-up proof for protected approvals"

// approvalStepUpHint points at --step-up when the server wants a fresh sign in check.
func approvalStepUpHint(err error) error {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == apiclient.StepUpRequiredCode {
		return fmt.Errorf("%w (this decision needs a fresh sign in check: rerun with --step-up)", err)
	}
	if errors.As(err, &apiErr) && apiErr.Code == stepUpSessionOnlyCode {
		return fmt.Errorf("%w (this token has no owner, step-up needs a signed in session or an owned token)", err)
	}
	return err
}

func runDeployApprovals(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, deployApprovalsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, deployApprovalsUsage(prog))
		return exitOK
	case "list":
		return runDeployApprovalsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "get":
		return runDeployApprovalsGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "approve":
		return runDeployApprovalsApprove(prog, args[1:], stdout, stderr, lookupEnv)
	case "wait":
		return runDeployApprovalsWait(prog, args[1:], stdout, stderr, lookupEnv)
	case "reject":
		return runDeployApprovalsReject(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown deploy-approvals subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, deployApprovalsUsage(prog))
		return exitUsage
	}
}

func deployApprovalsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s deploy-approvals list [--status STATUS] [--service NAME] [flags]   list pending (default) or decided approvals
  %[1]s deploy-approvals get <id> [flags]                                    show one approval
  %[1]s deploy-approvals approve <id> [flags]                                approve: the gated deploy/promote runs now
  %[1]s deploy-approvals wait <id> [--timeout D] [flags]                     block until approved, rejected or expired
  %[1]s deploy-approvals reject <id> [--reason TEXT] [flags]                 reject: the app's desired state is left untouched

A deploy or promote into an environment tagged "protected" does not
apply immediately even with --confirm: it becomes a pending approval a
different, sufficiently privileged user must approve first. The same
user or token that requested it cannot approve or reject its own
request.

Run "%[1]s deploy-approvals <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runDeployApprovalsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "deploy-approvals list", "print approvals as a JSON array to stdout and nothing else", stderr)
	var status, service string
	fs.StringVar(&status, "status", "", "filter by status: pending (default), all, approved, rejected, or expired")
	fs.StringVar(&service, "service", "", "filter to one app name")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, deployApprovalsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	approvals, err := client.ListDeployApprovals(context.Background(), status, service)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list deploy approvals: %w", err))
	}

	return writeResult(stdout, stderr, of, approvals, func() { printDeployApprovalsTable(stdout, approvals) })
}

func printDeployApprovalsTable(out io.Writer, approvals []deployApprovalResource) {
	if len(approvals) == 0 {
		_, _ = fmt.Fprintln(out, "no matching deploy approvals")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tACTION\tSERVICE\tIMAGE\tSTATUS\tREQUESTED BY\tCREATED\tALSO REMOVES\tCOMPOSE")
	for _, a := range approvals {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", a.ID, a.Action, a.ServiceName, a.Image, a.Status, a.RequestedByName, a.CreatedAt, orDash(approvalRemovesLine(a)), approvalComposeCell(a))
	}
	_ = tw.Flush()
}

// approvalComposeCell shows the file and profiles a held compose deploy would run, "-" for any other approval.
func approvalComposeCell(a deployApprovalResource) string {
	if a.Profiles == nil {
		return "-"
	}
	change := "profiles " + compose.ProfilesChange(a.DeployedProfiles, a.Profiles)
	if a.ComposePath == "" {
		return change
	}
	return a.ComposePath + ", " + change
}

func deployApprovalsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s deploy-approvals list [--status STATUS] [--service NAME] [flags]

Flags:
  --status string          filter by status: pending (default), all, approved, rejected, or expired
  --service string        filter to one app name
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print approvals as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runDeployApprovalsGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "deploy-approvals get", "print the approval as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, deployApprovalsGetUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "deploy-approvals get", "approval id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	a, err := client.GetDeployApproval(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get deploy approval %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, a, func() { printDeployApprovalHuman(stdout, a) })
}

func deployApprovalsGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s deploy-approvals get <id> [flags]

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the approval as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runDeployApprovalsApprove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "deploy-approvals approve", "print the decision result as JSON to stdout and nothing else", stderr)
	var stepUp bool
	fs.BoolVar(&stepUp, "step-up", false, stepUpFlagHelp)
	var stateDigest string
	fs.StringVar(&stateDigest, "state-digest", "", "the current state from get, required for a held agent action")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, deployApprovalsApproveUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "deploy-approvals approve", "approval id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	var result apiclient.DeployApprovalDecisionResult
	var err error
	if stepUp {
		result, err = withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.DeployApprovalDecisionResult, error) {
			return client.ApproveDeployApprovalWithState(context.Background(), id, stateDigest, p)
		})
	} else {
		result, err = client.ApproveDeployApprovalWithState(context.Background(), id, stateDigest, nil)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("approve deploy approval %q: %w", id, approvalStepUpHint(err)))
	}

	if err := renderResult(stdout, of.Format, of.Query, result, func() {
		if result.Approval.Status == "pending" {
			_, _ = fmt.Fprintf(stdout, "approval %q recorded: %d of %d distinct approvers; the deploy runs when the last one approves\n", id, result.Approval.ApprovalsReceived, result.Approval.ApprovalsRequired)
			return
		}
		if result.Approval.Action == approvalActionDeleteApp {
			_, _ = fmt.Fprintf(stdout, "approval %q approved: app %q deleted\n", id, sanitizeServerText(result.Approval.ServiceName))
			if result.TeardownPending {
				_, _ = fmt.Fprintln(stdout, "its containers are not removed yet; teardown retries automatically")
			}
			printVolumesKept(stdout, result.VolumesKept)
			printRemovalResults(stdout, result.Cleanup)
			return
		}
		if result.Approval.Action == approvalActionRestoreApp {
			_, _ = fmt.Fprintf(stdout, "approval %q approved: %s\n", id, restoredNotice(prog, sanitizeServerText(result.Approval.ServiceName)))
			return
		}
		_, _ = fmt.Fprintf(stderr, "approval %q approved; app %q now targets image %q; reconcile is asynchronous, check \"%s apps status %s\"\n", id, result.App.Name, result.App.Image, prog, result.App.Name)
		printAppHuman(stdout, result.App)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if len(result.VolumesKept) > 0 {
		return exitPartial
	}
	return cleanupExitCode(result.Cleanup)
}

func deployApprovalsApproveUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s deploy-approvals approve <id> [flags]

Approves a pending deploy approval: the gated deploy/promote runs now,
through the normal reconcile path. An approved delete also removes what
"deploy-approvals get" lists under "also removes", and exits 9 when a
part of that failed or was not confirmed, or data it had to destroy was kept. Fails with 403 if you are the same
user or token that requested it, or 409 if it is no longer pending.

Flags:
  --step-up                ask for your password (no echo) for protected approvals
  --state-digest string    the "current state" shown by get, required for a held agent action
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the decision result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runDeployApprovalsReject(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "deploy-approvals reject", "print the rejected approval as JSON to stdout and nothing else", stderr)
	var reason string
	fs.StringVar(&reason, "reason", "", "optional note explaining the rejection")
	var stepUp bool
	fs.BoolVar(&stepUp, "step-up", false, stepUpFlagHelp)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, deployApprovalsRejectUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "deploy-approvals reject", "approval id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	var a deployApprovalResource
	var err error
	if stepUp {
		a, err = withStepUp(stderr, func(p *apiclient.StepUpProof) (deployApprovalResource, error) {
			return client.RejectDeployApprovalWithProof(context.Background(), id, reason, p)
		})
	} else {
		a, err = client.RejectDeployApproval(context.Background(), id, reason)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("reject deploy approval %q: %w", id, approvalStepUpHint(err)))
	}

	return writeResult(stdout, stderr, of, a, func() {
		_, _ = fmt.Fprintf(stdout, "approval %q rejected\n", id)
		printDeployApprovalHuman(stdout, a)
	})
}

func deployApprovalsRejectUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s deploy-approvals reject <id> [--reason TEXT] [flags]

Rejects a pending deploy approval. The app's desired state is left
untouched; it never reaches reconcile.

Flags:
  --reason string          optional note explaining the rejection
  --step-up                ask for your password (no echo) for protected approvals
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the rejected approval as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

const (
	approvalActionDeleteApp  = "delete_app"
	approvalActionRestoreApp = "restore_app"
)

// restoredNotice says a restored app stays stopped, which is intended, and how to start it.
func restoredNotice(prog, app string) string {
	return fmt.Sprintf("app %q is restored but stopped; start it with \"%s apps start %s\"", app, prog, app)
}

// approvalRemovesLine names what approving a parked delete removes besides the app.
func approvalRemovesLine(a deployApprovalResource) string {
	labels := make([]string, 0, len(a.AlsoRemoves))
	for _, kind := range a.AlsoRemoves {
		labels = append(labels, cleanupLabel(kind))
	}
	return strings.Join(labels, ", ")
}

// printDeployApprovalHuman renders one deploy approval's key fields.
func printDeployApprovalHuman(out io.Writer, a deployApprovalResource) {
	_, _ = fmt.Fprintf(out, "id:            %s\n", a.ID)
	_, _ = fmt.Fprintf(out, "action:        %s\n", a.Action)
	_, _ = fmt.Fprintf(out, "service:       %s\n", a.ServiceName)
	if a.SourceServiceName != "" {
		_, _ = fmt.Fprintf(out, "source:        %s\n", a.SourceServiceName)
	}
	_, _ = fmt.Fprintf(out, "image:         %s\n", a.Image)
	if a.ComposePath != "" {
		_, _ = fmt.Fprintf(out, "compose file:  %s\n", a.ComposePath)
	}
	if a.Profiles != nil {
		_, _ = fmt.Fprintf(out, "profiles:      %s\n", compose.ProfilesChange(a.DeployedProfiles, a.Profiles))
	}
	_, _ = fmt.Fprintf(out, "status:        %s\n", a.Status)
	if removes := approvalRemovesLine(a); removes != "" {
		_, _ = fmt.Fprintf(out, "also removes:  %s (data volumes are kept)\n", removes)
	}
	_, _ = fmt.Fprintf(out, "requested by:  %s\n", a.RequestedByName)
	if a.StateDigest != "" {
		_, _ = fmt.Fprintf(out, "covers state:  %s\n", a.StateDigest)
	}
	if a.CurrentStateDigest != "" {
		_, _ = fmt.Fprintf(out, "current state: %s\n", a.CurrentStateDigest)
	}
	_, _ = fmt.Fprintf(out, "created:       %s\n", a.CreatedAt)
	_, _ = fmt.Fprintf(out, "expires:       %s\n", a.ExpiresAt)
	if a.DecidedAt != "" {
		_, _ = fmt.Fprintf(out, "decided by:    %s\n", a.ApprovedByName)
		_, _ = fmt.Fprintf(out, "decided at:    %s\n", a.DecidedAt)
	}
	if a.Reason != "" {
		_, _ = fmt.Fprintf(out, "reason:        %s\n", a.Reason)
	}
}

// Pending approval is printed plainly so a human does not assume the deploy already happened.
func printDeployApprovalPendingHuman(out io.Writer, prog string, a deployApprovalResource) {
	_, _ = fmt.Fprintf(out, "deploy of %q to image %q is pending approval (id %s)\n", a.ServiceName, a.Image, a.ID)
	_, _ = fmt.Fprintln(out, "the target environment is protected: a different, sufficiently privileged user must approve it before it deploys.")
	_, _ = fmt.Fprintf(out, "check status: %s deploy-approvals get %s\n", prog, a.ID)
}
