package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/iac"
)

// Exit codes of apply, diff and export. They follow terraform's
// -detailed-exitcode: any failure is 1, pending changes are 2.
const (
	iacExitError   = 1
	iacExitPending = 2
)

type applyFlags struct {
	files           stringListFlag
	overlays        stringListFlag
	dryRun          *bool
	prune           *bool
	yes             *bool
	project         *string
	source          *string
	noDeploy        *bool
	continueOnError *bool
	exitCode        *bool
	summary         *bool
	out             *string
	planFile        *string
	fs              *flag.FlagSet
	secrets         stringMapFlag
	vars            stringMapFlag
	varFiles        stringListFlag
	values          stringListFlag
	allowEnv        stringListFlag
	serverSide      serverSideFlags
	wait            *applyWaitFlags
}

func applyUsage(prog, name string) string {
	return fmt.Sprintf(`Usage:
  %[1]s %[2]s -f file|dir|- [flags]

Validates the resource files, prints the plan, and (apply only) applies it
through the API with your own permissions. Exit codes: 0 no changes or
applied, 1 error, 2 changes pending (with --exit-code, or always for diff).

Flags:
  -f PATH              resource file, directory or "-" for stdin (repeatable)
  --overlay DIR        patch the documents by kind and name with the files in DIR (repeatable, later
                       wins); maps merge, lists and scalars replace, null removes a key
  --dry-run[=server]   print the plan, change nothing; with --server-side the server merges and validates
  --server-side        merge each App or Database document on the server, owning only the fields sent
  --field-manager NAME who owns the fields of a --server-side apply (default: the command name)
  --force-conflicts    with --server-side, take over fields another manager owns
  --exit-code          with --dry-run, exit 2 when changes are pending
  --summary            print the plan as markdown for a PR comment; implies --dry-run
  --out FILE           with --dry-run, save the reviewed plan to FILE (0600, no secret values)
  --plan FILE          apply a saved plan; refused when the files or the live state changed since
  --prune              delete what this --source created and the files no longer declare
  --source NAME        tag apps this run manages; required by --prune
  --project P          only the documents belonging to project P
  --yes                do not ask for confirmation
  --secret K=env:VAR   store a secret value read from an env var (or K=file:PATH); K or app/K
  --var NAME=VALUE     value for a ${{ env.NAME }} placeholder (repeatable, wins over the others)
  --values FILE.yaml   flat YAML map of placeholder values per environment (repeatable, later
                       wins); beats --var-file and the environment, loses to --var.
                       Credential looking keys are refused.
  --var-file PATH      KEY=VALUE lines (dotenv format) for placeholders (repeatable)
  --allow-env NAMES    comma separated names (or PREFIX*) that placeholders may read from
                       your environment; nothing else is read from it. Credential
                       looking names (AWS_*, *TOKEN*, *SECRET*, *_KEY*) need their exact name.
  --no-deploy          do not restart running apps to apply env changes
  --continue-on-error  keep applying after an item fails
%[4]s%[3]s`, prog, name, commonFlagsHelp, applyWaitHelp)
}

func bindApplyFlags(fs *flag.FlagSet, diff bool) *applyFlags {
	f := &applyFlags{secrets: stringMapFlag{}, vars: stringMapFlag{}, fs: fs}
	fs.Var(&f.files, "f", "resource file, directory or - for stdin (repeatable)")
	fs.Var(&f.overlays, "overlay", "directory of per-environment patch documents (repeatable)")
	dry := diff
	f.dryRun = &dry
	fs.Var(&dryRunFlag{on: f.dryRun, mode: "true"}, "dry-run", "print the plan and change nothing (=server with --server-side)")
	f.serverSide = serverSideFlags{
		on:      fs.Bool("server-side", false, "merge documents on the server, owning only the fields sent"),
		manager: fs.String("field-manager", "", "field manager name for --server-side"),
		force:   fs.Bool("force-conflicts", false, "with --server-side, take over fields another manager owns"),
	}
	f.prune = fs.Bool("prune", false, "delete managed resources absent from the files")
	f.yes = fs.Bool("yes", false, "do not ask for confirmation")
	f.project = fs.String("project", "", "only the documents belonging to this project")
	f.source = fs.String("source", "", "name of this apply source, tags the apps it manages")
	f.noDeploy = fs.Bool("no-deploy", false, "do not restart running apps to apply env changes")
	f.continueOnError = fs.Bool("continue-on-error", false, "keep applying after an item fails")
	f.out = fs.String("out", "", "with --dry-run, save the plan to this file")
	f.planFile = fs.String("plan", "", "apply the plan saved by --dry-run --out")
	f.exitCode = fs.Bool("exit-code", diff, "with --dry-run, exit 2 when changes are pending")
	f.summary = fs.Bool("summary", false, "print the plan as markdown and change nothing")
	fs.Var(f.secrets, "secret", "K=env:VAR or K=file:PATH, store a secret value at apply time")
	fs.Var(f.vars, "var", "NAME=VALUE for a ${{ env.NAME }} placeholder")
	fs.Var(&f.varFiles, "var-file", "file of KEY=VALUE lines for placeholders (repeatable)")
	fs.Var(&f.values, "values", "flat YAML file of placeholder values (repeatable, later wins)")
	f.wait = bindApplyWaitFlags(fs)
	fs.Var(&f.allowEnv, "allow-env", "NAME[,NAME] or PREFIX* that placeholders may read from the environment")
	return f
}

func runApply(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runApplyKind(prog, "apply", false, args, stdout, stderr, lookupEnv)
}

func runDiff(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runApplyKind(prog, "diff", true, args, stdout, stderr, lookupEnv)
}

func runApplyKind(prog, name string, diff bool, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var af *applyFlags
	c, code, ok := parseCLICall(prog, name, applyUsage(prog, name), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) { af = bindApplyFlags(fs, diff) })
	if !ok {
		return code
	}
	if *af.wait.on && *af.serverSide.on {
		return iacFail(c, newValidationError("--wait is not supported with --server-side"))
	}
	if *af.summary {
		if err := checkSummaryFlags(af, c.jsonOut); err != nil {
			return iacFail(c, err)
		}
		*af.dryRun = true
	}
	if *af.serverSide.on && !diff {
		return runServerSideApply(c, prog, af, af.serverSide)
	}
	if err := checkPlanFileFlags(af, diff); err != nil {
		return iacFail(c, err)
	}
	var saved *savedPlan
	var req apiclient.IaCRequest
	var err error
	if *af.planFile != "" {
		var sp savedPlan
		if sp, err = readSavedPlan(*af.planFile); err == nil {
			saved = &sp
			req, err = requestFromSavedPlan(sp, af, lookupEnv)
		}
	} else {
		req, err = buildIaCRequest(af, lookupEnv)
	}
	if err != nil {
		return iacFail(c, err)
	}
	ctx := context.Background()
	plan, estimate, err := c.client.PlanIaCEstimated(ctx, req)
	if err != nil {
		return iacFail(c, err)
	}
	if saved != nil {
		if err := checkSavedPlan(*saved, plan); err != nil {
			return iacFail(c, err)
		}
	}
	stopAfterPlan := *af.dryRun || !plan.Pending() || (plan.Summary.Error > 0 && !*af.continueOnError)
	if *af.summary {
		printPlanSummary(stdout, plan)
	} else if stopAfterPlan {
		if c.jsonOut {
			_ = c.render(plan, func() {})
		} else {
			printPlan(stdout, plan)
		}
	} else if !c.jsonOut {
		printPlan(stdout, plan)
	}
	if !*af.summary && !c.jsonOut {
		printPlanEstimate(stdout, estimate)
	}
	if *af.out != "" && plan.Summary.Error > 0 {
		_, _ = fmt.Fprintln(stderr, "the plan has errors, so it was not saved to "+*af.out)
	} else if *af.out != "" {
		if err := writeSavedPlan(*af.out, newSavedPlan(req, plan, time.Now())); err != nil {
			return iacFail(c, err)
		}
		_, _ = fmt.Fprintln(stderr, "saved plan to "+*af.out+" (apply it with --plan; values and secrets are not stored, pass them again)")
	}
	if !*af.dryRun && plan.Summary.Error > 0 && !*af.continueOnError {
		_, _ = fmt.Fprintln(stderr, "the plan has errors; nothing was applied (use --continue-on-error to apply the rest)")
		return iacExitError
	}
	if stopAfterPlan {
		return planExit(plan, af)
	}
	if !*af.yes {
		if err := confirmApply(stderr, af, plan); err != nil {
			return iacFail(c, err)
		}
	}
	req.ExpectedPlanHash = plan.Hash
	res, err := c.client.ApplyIaC(ctx, req)
	if err != nil {
		return iacFail(c, err)
	}
	var waited []appWaitResult
	if *af.wait.on && res.OK() {
		waited = waitForApps(ctx, c, af.wait, lookupEnv, appsToWaitFor(res))
	}
	switch {
	case c.jsonOut && *af.wait.on:
		_ = c.render(waitedApply{Result: res, Wait: waited}, func() {})
	case c.jsonOut:
		_ = c.render(res, func() {})
	default:
		printApplyResult(stdout, res)
		printWaitResults(stdout, waited)
	}
	if !res.OK() || waitFailed(waited) {
		return iacExitError
	}
	return exitOK
}

// checkPlanFileFlags keeps --out to dry runs and stops --plan from being mixed
// with flags it already fixes, so the applied request is the reviewed one.
func checkPlanFileFlags(af *applyFlags, diff bool) error {
	if *af.out != "" && !*af.dryRun {
		return newValidationError("--out needs --dry-run: it saves the plan a dry run printed")
	}
	if *af.planFile == "" {
		return nil
	}
	if diff || *af.dryRun {
		return newValidationError("--plan applies a saved plan; it cannot be combined with --dry-run or diff")
	}
	if *af.out != "" {
		return newValidationError("--plan and --out cannot be combined")
	}
	if *af.serverSide.on {
		return newValidationError("--plan cannot be combined with --server-side")
	}
	var conflicts []string
	af.fs.Visit(func(fl *flag.Flag) {
		switch fl.Name {
		case "f", "overlay", "prune", "source", "project", "no-deploy", "continue-on-error":
			conflicts = append(conflicts, "--"+fl.Name)
		}
	})
	if len(conflicts) > 0 {
		return newValidationError("%s come from the saved plan and cannot be passed with --plan", strings.Join(conflicts, ", "))
	}
	return nil
}

func planExit(plan iac.Plan, af *applyFlags) int {
	switch {
	case plan.Summary.Error > 0:
		return iacExitError
	case plan.Pending() && *af.exitCode:
		return iacExitPending
	}
	return exitOK
}

func iacFail(c cliCall, err error) int {
	_ = c.fail(err)
	return iacExitError
}

func buildIaCRequest(af *applyFlags, lookupEnv func(string) (string, bool)) (apiclient.IaCRequest, error) {
	if len(af.files) == 0 {
		return apiclient.IaCRequest{}, newValidationError("pass at least one -f file, directory or -")
	}
	if *af.prune && *af.source == "" {
		return apiclient.IaCRequest{}, newValidationError("--prune needs --source: only resources that source created are ever deleted")
	}
	files, attachments, err := readIaCInput(af.files)
	if err != nil {
		return apiclient.IaCRequest{}, err
	}
	if len(af.overlays) > 0 {
		if files, err = applyOverlays(files, af.overlays); err != nil {
			return apiclient.IaCRequest{}, err
		}
	}
	vars, err := resolveVars(files, varSources{vars: af.vars, varFiles: af.varFiles, values: af.values, allowEnv: af.allowEnv}, lookupEnv)
	if err != nil {
		return apiclient.IaCRequest{}, err
	}
	secrets, err := resolveSecretFlags(af.secrets, lookupEnv)
	if err != nil {
		return apiclient.IaCRequest{}, err
	}
	return apiclient.IaCRequest{
		Files: files, Source: *af.source, Project: *af.project, Prune: *af.prune, Secrets: secrets,
		Vars: vars, NoDeploy: *af.noDeploy, ContinueOnError: *af.continueOnError, Attachments: attachments,
	}, nil
}

func confirmApply(stderr io.Writer, af *applyFlags, plan iac.Plan) error {
	for _, f := range af.files {
		if f == "-" {
			return newValidationError("stdin holds the files, so confirmation is not possible: pass --yes")
		}
	}
	q := fmt.Sprintf("Apply %d change(s)", plan.Summary.Create+plan.Summary.Update+plan.Summary.Delete)
	if plan.Summary.Delete > 0 {
		q += fmt.Sprintf(", including %d DELETION(S)", plan.Summary.Delete)
	}
	return confirmAction(stdinSource, stderr, q, false, "--yes")
}

func exportUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s export [--project P] [--app A] [--domain HOST] [-o DIR|-] [--include-env-values=false] [flags]

Writes the live state as resource documents. Output is stable, so exporting
twice gives identical files. Secret values are never written: secret env vars
become secretRef, and secret looking values become ${{ env.NAME }} placeholders.
Supply those at apply time with --var, --var-file or --allow-env.

Flags:
  --project P                  only this project and what it holds
  --app A                      only this app and its load balancer, pipelines and alert rules
  --domain HOST                only the Domain document of this host, with every proxy setting it has
  -o DIR|-                     directory to write one file per document, or - for stdout (default -)
  --include-env-values=false   write every plain env value as a ${{ env.NAME }} placeholder
                               (always the case without the read:sensitive ability)
%[2]s`, prog, commonFlagsHelp)
}

func runExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "destinations", "audit":
			return runDataExport(prog, args, stdout, stderr, lookupEnv)
		}
	}
	var project, app, domain, outDir *string
	var includeEnv *bool
	c, code, ok := parseCLICall(prog, "export", exportUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		project = fs.String("project", "", "only this project")
		app = fs.String("app", "", "only this app")
		domain = fs.String("domain", "", "only the Domain document of this host")
		outDir = fs.String("o", "-", "output directory, or - for stdout")
		includeEnv = fs.Bool("include-env-values", true, "write plain env values (false writes placeholders)")
	})
	if !ok {
		return code
	}
	var res iac.ExportResult
	var err error
	if *domain != "" {
		res, err = c.client.ExportIaCDomain(context.Background(), *app, *domain)
	} else {
		res, err = c.client.ExportIaC(context.Background(), *project, *app, *includeEnv)
	}
	if err != nil {
		return iacFail(c, err)
	}
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintln(stderr, "warning: "+w)
	}
	if exportHasPlaceholders(res) {
		_, _ = fmt.Fprintln(stderr, "note: at apply time supply placeholder values with --var NAME=VALUE, --var-file PATH or --allow-env NAME")
	}
	if c.jsonOut {
		return c.render(res, func() {})
	}
	if *outDir == "-" {
		_, _ = fmt.Fprint(stdout, res.Join())
		return exitOK
	}
	if err := writeExport(*outDir, res); err != nil {
		return iacFail(c, err)
	}
	_, _ = fmt.Fprintf(stderr, "wrote %d file(s) to %s\n", len(res.Files), *outDir)
	return exitOK
}

func writeExport(dir string, res iac.ExportResult) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	for _, f := range res.Files {
		name := filepath.Base(f.Name)
		if name != f.Name || strings.HasPrefix(name, ".") {
			return fmt.Errorf("refusing to write unexpected file name %q", f.Name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(f.Content), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	return nil
}

func exportHasPlaceholders(res iac.ExportResult) bool {
	for _, f := range res.Files {
		if envPlaceRe.MatchString(f.Content) {
			return true
		}
	}
	return false
}
