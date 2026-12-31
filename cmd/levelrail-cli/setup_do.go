package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	setupStepPublicAddress = "public_address"
	setupStepFirstBackup   = "first_backup"
	setupStepVerify        = "verified_restore"
)

// setupRunnable are the steps "setup do" can finish without a choice or a credential.
var setupRunnable = map[string]bool{setupStepPublicAddress: true, setupStepFirstBackup: true, setupStepVerify: true}

// setupManualCommands is the command for every step that needs a choice, a credential or a person.
var setupManualCommands = map[string]string{
	"onboarding":       "onboarding status",
	"secure_admin":     "auth 2fa setup",
	"sign_in_recovery": "tokens create --name approver --abilities signin:approve --expires-in-days 30",
	"security_review":  "settings runtime list",
	"git_provider":     "git-providers add --type <type>",
	"connect_node":     "nodes add",
	"first_app":        "up",
	"access":           "setup access set --mode ip|domain|tunnel",
	"first_database":   "databases create --interactive",
	"connect_agent":    "agents login --name <name> --client <kind>",
	"app_domain":       "domains add <app> <domain>",
	"dns":              "dns providers add",
	"tls":              "domains fix-https <domain>",
	"backup_target":    "backup-targets create --name <name> --provider <provider> --bucket <bucket> --access-key-id <id> --secret-access-key <key>",
	"notifications":    "channels create --name <name> --kind <kind>",
	"teammate":         "teams invites create org_default --role developer --email <email>",
	"upgrades":         "settings updates set --channel <channel> --auto-update",
	"first_backup":     "control-plane-backups create",
	"verified_restore": "control-plane-backups verify <name>",
}

// setupAddressAdvice replaces a command: only the https page itself proves the address works.
const setupAddressAdvice = "Open the dashboard at its https address and save it there, under Settings, Addresses."

// setupCommand is the command for a step, or "" for a step this CLI does not know.
func setupCommand(prog, id string) string {
	// ref: 4a4ada8e829c
	if setupRunnable[id] {
		return prog + " setup do " + id
	}
	if c, ok := setupManualCommands[id]; ok {
		return prog + " " + c
	}
	return ""
}

// setupHint is a line that goes with a step's command, or "".
func setupHint(prog, id string) string {
	if id == "teammate" {
		return fmt.Sprintf("org_default is the default team and only an instance admin (root ability) can invite to it; for a team you administer, get its id with %s teams list.", prog)
	}
	return ""
}

type setupDoResult struct {
	Hint    string   `json:"hint,omitempty"`
	Step    string   `json:"step,omitempty"`
	Action  string   `json:"action"`
	Command string   `json:"command,omitempty"`
	Href    string   `json:"href,omitempty"`
	Plan    []string `json:"plan,omitempty"`
	Result  string   `json:"result,omitempty"`
	State   string   `json:"state,omitempty"`
}

// setupPlan is what one runnable step would change, and the call that does it.
type setupPlan struct {
	lines    []string
	question string
	// run returns the outcome line and whether the server says it worked.
	run func(ctx context.Context) (string, bool, error)
	// manual is set when the server has nothing it can apply by itself.
	manual bool
}

type setupDoOptions struct {
	step        string
	dryRun, yes bool
}

func runSetupDo(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "setup do", "print the result as JSON to stdout and nothing else", stderr)
	dryRun := fs.Bool("dry-run", false, "show what would change and write nothing")
	yes := fs.Bool("yes", false, "skip the confirmation prompt")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s setup do [step] [--dry-run] [--yes]\n\nRuns the next open step that needs no input (public_address, first_backup,\nverified_restore), or the named one. It shows the change and asks first. For\nevery other step it prints the command to run.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("setup do takes at most one step id"))
	}
	opts := setupDoOptions{step: fs.Arg(0), dryRun: *dryRun, yes: *yes}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("setup do: %w", err))
	}
	render := func(res setupDoResult, code int) int {
		if rc := finishRender(stdout, stderr, of, res, func() { printSetupDo(stdout, res) }); rc != exitOK {
			return rc
		}
		return code
	}

	g, err := client.GetSetupGuide(ctx)
	if err != nil {
		return fail(err)
	}

	step, plan, err := pickSetupStep(ctx, prog, client, g, opts.step)
	if err != nil {
		return fail(err)
	}
	if step.ID == "" {
		return render(setupDoResult{Action: "none", Result: fmt.Sprintf("Nothing left to do. Ready for production: %d%%.", g.ReadyPercent)}, exitOK)
	}
	res := setupDoResult{Step: step.ID, Href: step.Href, State: step.State, Command: setupCommand(prog, step.ID), Hint: setupHint(prog, step.ID)}

	switch {
	case step.State == "done":
		res.Action, res.Result = "none", setupTitle(step)+" is already done."
		return render(res, exitOK)
	case step.State == "skipped":
		return fail(newValidationError("%s is skipped, run %q first", step.ID, prog+" setup undo "+step.ID))
	case step.State == "not_applicable":
		return fail(newValidationError("%s does not apply: %s", step.ID, setupNote(step)))
	case len(step.BlockedBy) > 0:
		first := step.BlockedBy[0]
		next := setupCommand(prog, first)
		if next == "" {
			next = prog + " setup status"
		}
		return fail(newValidationError("%s has to come first, run %q", first, next))
	}

	if plan == nil && setupRunnable[step.ID] {
		if plan, err = buildSetupPlan(ctx, client, step.ID); err != nil {
			return fail(err)
		}
	}
	if plan == nil || plan.manual {
		res.Action = "manual"
		if plan != nil {
			// Only the address step has a manual plan.
			res.Plan, res.Command = plan.lines, ""
		}
		return render(res, exitOK)
	}

	res.Plan = plan.lines
	if opts.dryRun {
		res.Action = "planned"
		return render(res, exitOK)
	}
	for _, l := range plan.lines {
		_, _ = fmt.Fprintln(stderr, l)
	}
	// A new sign-in address is never applied on --yes alone unless the step was named.
	yesOK := opts.yes && (opts.step != "" || step.ID != setupStepPublicAddress)
	yesFlag := "--yes"
	if opts.yes && !yesOK {
		yesFlag = "the step id with --yes"
	}
	if err := confirmAction(stdinSource, stderr, plan.question, yesOK, yesFlag); err != nil {
		return fail(err)
	}
	outcome, worked, err := plan.run(ctx)
	if err != nil {
		return fail(err)
	}
	res.Action, res.Result, res.Command = "ran", outcome, ""

	code := exitOK
	if !worked {
		code = exitCheckFailed
	}
	// The guide derives "done" from real state, so report what it says now.
	after, err := client.GetSetupGuide(ctx)
	if err != nil {
		res.State = ""
		_, _ = fmt.Fprintf(stderr, "could not read the checklist again: %v\n", err)
		return render(res, code)
	}
	// A step the server no longer lists has no state to report.
	now, _ := findSetupStep(after, step.ID)
	res.State = now.State
	return render(res, code)
}

func findSetupStep(g apiclient.SetupGuideResource, id string) (apiclient.SetupGuideStep, bool) {
	i := slices.IndexFunc(g.Steps, func(s apiclient.SetupGuideStep) bool { return s.ID == id })
	if i < 0 {
		return apiclient.SetupGuideStep{}, false
	}
	return g.Steps[i], true
}

// pickSetupStep returns the named step, else the first open step that can run now, else the guide's next one.
func pickSetupStep(ctx context.Context, prog string, client *Client, g apiclient.SetupGuideResource, name string) (apiclient.SetupGuideStep, *setupPlan, error) {
	if name != "" {
		s, ok := findSetupStep(g, name)
		if !ok {
			return s, nil, newValidationError("unknown setup step %q, see %q", name, prog+" setup status")
		}
		return s, nil, nil
	}
	for _, s := range g.Steps {
		if !setupRunnable[s.ID] || len(s.BlockedBy) > 0 || (s.State != "todo" && s.State != "in_progress") {
			continue
		}
		plan, err := buildSetupPlan(ctx, client, s.ID)
		if err != nil {
			return s, nil, err
		}
		if !plan.manual {
			return s, plan, nil
		}
	}
	s, _ := findSetupStep(g, g.NextStep)
	return s, nil, nil
}

func buildSetupPlan(ctx context.Context, client *Client, id string) (*setupPlan, error) {
	switch id {
	case setupStepFirstBackup:
		return firstBackupPlan(ctx, client)
	case setupStepVerify:
		return verifyBackupPlan(ctx, client)
	case setupStepPublicAddress:
		return publicAddressPlan(ctx, client)
	}
	return nil, fmt.Errorf("no runner for step %q", id)
}

func firstBackupPlan(ctx context.Context, client *Client) (*setupPlan, error) {
	list, err := client.ListControlPlaneBackups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list control plane backups: %w", err)
	}
	return &setupPlan{
		lines: []string{
			fmt.Sprintf("Take a snapshot of the control plane database on the server. Snapshots now: %d.", len(list)),
			"Nothing is replaced or deleted. The master key is not included.",
		},
		question: "Take the snapshot",
		run: func(ctx context.Context) (string, bool, error) {
			b, err := client.CreateControlPlaneBackup(ctx)
			if err != nil {
				return "", false, fmt.Errorf("create control plane backup: %w", err)
			}
			return fmt.Sprintf("created %s (%d bytes)", b.Name, b.SizeBytes), true, nil
		},
	}, nil
}

func verifyBackupPlan(ctx context.Context, client *Client) (*setupPlan, error) {
	list, err := client.ListControlPlaneBackups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list control plane backups: %w", err)
	}
	if len(list) == 0 {
		return nil, newValidationError("there is no snapshot to verify, run setup do %s first", setupStepFirstBackup)
	}
	b := list[0]
	last := "never verified"
	if b.VerifiedOK != nil {
		last = "last check failed at " + b.VerifiedAt
		if *b.VerifiedOK {
			last = "last verified at " + b.VerifiedAt
		}
	}
	return &setupPlan{
		lines: []string{
			fmt.Sprintf("Verify the newest snapshot %s (created %s, %s).", b.Name, b.CreatedAt, last),
			"Checks its checksum, integrity and schema, and records the result. Nothing is restored.",
		},
		question: "Verify " + b.Name,
		run: func(ctx context.Context) (string, bool, error) {
			v, err := client.VerifyControlPlaneBackup(ctx, b.Name)
			if err != nil {
				return "", false, fmt.Errorf("verify control plane backup %q: %w", b.Name, err)
			}
			if v.OK {
				return "backup " + b.Name + " verified", true, nil
			}
			var bad []string
			for _, c := range v.Checks {
				if !c.OK {
					bad = append(bad, c.Name+": "+c.Detail)
				}
			}
			return "backup " + b.Name + " FAILED verification (" + strings.Join(bad, "; ") + ")", false, nil
		},
	}, nil
}

func publicAddressPlan(ctx context.Context, client *Client) (*setupPlan, error) {
	shown, err := client.PreviewFix(ctx, dashboardHTTPSFixID)
	if err != nil {
		return nil, fmt.Errorf("preview dashboard address fix: %w", err)
	}
	if !shown.Failing || shown.Blocked != "" {
		lines := []string{"No address can be applied automatically: " + shown.Detail}
		if shown.Blocked != "" {
			lines = append(lines, shown.Blocked)
		}
		return &setupPlan{manual: true, lines: append(lines, setupAddressAdvice)}, nil
	}
	lines := []string{"Now: " + shown.Detail}
	for _, c := range shown.Changes {
		lines = append(lines, strings.TrimSpace("  - "+c.Label+" "+c.Detail))
	}
	return &setupPlan{
		lines:    lines,
		question: "Change the address people sign in with",
		run: func(ctx context.Context) (string, bool, error) {
			// The apply call takes no plan hash, so refuse here if what was shown moved.
			now, err := client.PreviewFix(ctx, dashboardHTTPSFixID)
			if err != nil {
				return "", false, fmt.Errorf("preview dashboard address fix: %w", err)
			}
			if now.Failing != shown.Failing || now.Detail != shown.Detail || !slices.Equal(now.Changes, shown.Changes) {
				return "", false, newValidationError("the plan changed since it was shown, nothing was applied: run the command again")
			}
			res, err := client.ApplyFix(ctx, dashboardHTTPSFixID, nil)
			if err != nil {
				return "", false, fmt.Errorf("apply dashboard address fix: %w", err)
			}
			out := res.Outcome + ": " + res.Detail
			// A skip only counts when the check is no longer failing.
			worked := res.Outcome == "fixed" || (res.Outcome == "skipped" && !res.View.Failing)
			if !worked {
				out += "\n" + setupAddressAdvice
			}
			return out, worked, nil
		},
	}, nil
}

func printSetupDo(out io.Writer, r setupDoResult) {
	switch r.Action {
	case "none":
		_, _ = fmt.Fprintln(out, r.Result)
	case "planned":
		for _, l := range r.Plan {
			_, _ = fmt.Fprintln(out, l)
		}
		_, _ = fmt.Fprintf(out, "Dry run, nothing changed. Run: %s\n", r.Command)
	case "manual":
		for _, l := range r.Plan {
			_, _ = fmt.Fprintln(out, l)
		}
		if r.Command == "" && len(r.Plan) > 0 {
			return
		}
		if r.Command == "" {
			_, _ = fmt.Fprintf(out, "%s: open %s in the dashboard\n", r.Step, r.Href)
			return
		}
		_, _ = fmt.Fprintf(out, "%s needs your input. Run: %s\nOr open %s in the dashboard.\n", r.Step, r.Command, r.Href)
		if r.Hint != "" {
			_, _ = fmt.Fprintln(out, r.Hint)
		}
	default:
		_, _ = fmt.Fprintln(out, r.Result)
		if r.State != "" {
			_, _ = fmt.Fprintf(out, "%s is now: %s\n", r.Step, setupStateLabel[r.State])
		}
	}
}
