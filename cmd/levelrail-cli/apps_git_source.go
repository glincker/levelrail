package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Multi-service git sources are dashboard-only; use 'apps deploy-spec' for them from the CLI.
func runAppsGitSource(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsGitSourceUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsGitSourceUsage(prog))
		return exitOK
	case "health":
		return runAppsGitSourceHealth(prog, args[1:], stdout, stderr, lookupEnv)
	case "repoint":
		return runAppsGitSourceRepoint(prog, args[1:], stdout, stderr, lookupEnv)
	case "validate":
		return runAppsGitSourceValidate(prog, args[1:], stdout, stderr, lookupEnv)
	case "detect":
		return runAppsGitSourceDetect(prog, args[1:], stdout, stderr, lookupEnv)
	case "affected":
		return runAppsGitSourceAffected(prog, args[1:], stdout, stderr, lookupEnv)
	case "decisions":
		return runAppsGitSourceDecisions(prog, args[1:], stdout, stderr, lookupEnv)
	case "commits":
		return runAppsGitSourceCommits(prog, args[1:], stdout, stderr, lookupEnv)
	case "get", "show":
		return runAppsGitSourceGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runAppsGitSourceSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "settings":
		return runAppsGitSourceSettings(prog, args[1:], stdout, stderr, lookupEnv)
	case "webhook":
		return runAppsGitSourceWebhook(prog, args[1:], stdout, stderr, lookupEnv)
	case "rotate-secret":
		return runAppsGitSourceRotateSecret(prog, args[1:], stdout, stderr, lookupEnv)
	case "register-webhook":
		return runAppsGitSourceRegisterWebhook(prog, args[1:], stdout, stderr, lookupEnv)
	case "ssh-key":
		return runAppsGitSourceSSHKey(prog, args[1:], stdout, stderr, lookupEnv)
	case "plan":
		return runAppsGitSourcePlan(prog, args[1:], stdout, stderr, lookupEnv)
	case "compose":
		return runAppsGitSourceCompose(prog, args[1:], stdout, stderr, lookupEnv)
	case "compose-deploy":
		return runAppsGitSourceComposeDeploy(prog, args[1:], stdout, stderr, lookupEnv)
	case "build-args":
		return runAppsGitSourceBuildArgs(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy":
		return runAppsGitSourceDeploy(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete", "disconnect":
		return runAppsGitSourceDelete(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps git-source subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsGitSourceUsage(prog))
		return exitUsage
	}
}

func appsGitSourceUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps git-source get <name> [flags]                              show an app's connected repo
  %[1]s apps git-source show <name> [flags]                             same as get
  %[1]s apps git-source commits <name> [--branch B] [flags]             newest commits with deploy status and suggestions
  %[1]s apps git-source plan <name> [--repo URL --branch B] [flags]     preview attaching a repo: what is kept, suggested build
  %[1]s apps git-source set <name> --repo URL [--branch B --build-pack T --deploy]   connect (or edit) a repo, also for an app deployed from an image or upload
  %[1]s apps git-source deploy <name> [--branch B] [flags]              build and deploy the connected branch now
  %[1]s apps git-source set <name> --build-type T --dockerfile P --base-directory D   change only the build settings
  %[1]s apps git-source set <name> --build-type static [--build-command C --publish-dir D | --infer-build]   build a static site, then serve it
  %[1]s apps git-source health [--app <name>] [flags]                   apps whose repository or branch is broken
  %[1]s apps git-source repoint --from URL --to URL [--branch old=new] [--yes]   move apps to a new address
  %[1]s apps git-source validate <name> [flags]                         check repo access with the deploy credential and show the fix
  %[1]s apps git-source detect <name> [--apply|--package <dir>] [flags] list Dockerfiles, build roots and workspace packages
  %[1]s apps git-source affected <name> --files a,b [flags]             dry run: which packages a change would redeploy
  %[1]s apps git-source affected <name> --base sha --head sha [flags]   preview what a commit range rebuilds
  %[1]s apps git-source decisions <name> [flags]                        why recent pushes did or did not rebuild
  %[1]s apps git-source settings <name> [flags]                         set push path filters and forge status reporting
  %[1]s apps git-source webhook <name> [--rotate] [flags]               print the URL, content type and events for the provider
  %[1]s apps git-source webhook repair <name> [flags]                   list hooks, create the push webhook only if missing
  %[1]s apps git-source rotate-secret <name> [flags]                    mint a fresh webhook secret, shown once
  %[1]s apps git-source register-webhook <name> [flags]                 register the push and pull request webhook on the provider again
  %[1]s apps git-source ssh-key show|generate|rotate|delete <name> [flags]  manage the SSH deploy key for a private repo
  %[1]s apps git-source disconnect <name> [flags]                       disconnect an app's repo, the running image keeps serving
  %[1]s apps git-source delete <name> [flags]                           same as disconnect

Run "%[1]s apps git-source <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsGitSourceGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source get", "print the git source as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps git-source get <name> [flags]\n\nShows an app's connected repo, if any.\n\nFlags:\n", prog))

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source get", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	gs, err := client.GetGitSource(context.Background(), name)
	if err != nil {
		code := reportError(stdout, stderr, jsonOut, fmt.Errorf("get git source for app %q: %w", name, err))
		if !jsonOut && isAPINotFound(err) {
			_, _ = fmt.Fprint(stderr, noGitSourceHint(prog, name))
		}
		return code
	}

	return writeResult(stdout, stderr, of, gs, func() { printGitSourceHuman(stdout, gs) })
}

func runAppsGitSourceSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source set", "print the git source as JSON to stdout and nothing else", stderr)
	var repoURL, branch, buildType, buildPath, token, triggerMode, baseDirectory string
	fs.StringVar(&repoURL, "repo-url", "", "repo URL to connect (required for the first connect)")
	fs.StringVar(&repoURL, "repo", "", "alias for --repo-url")
	var deployNow, showSecret bool
	fs.BoolVar(&showSecret, "show-secret", false, "print the webhook secret generated on first connect (hidden by default, also from --json)")
	fs.BoolVar(&deployNow, "deploy", false, "build and deploy the branch right after connecting; the running image serves until the build succeeds")
	fs.StringVar(&branch, "branch", "", "branch to deploy on push (new source default: the server's default branch)")
	fs.StringVar(&buildType, "build-type", "", "dockerfile, railpack, or static (default: dockerfile)")
	fs.StringVar(&buildType, "build-pack", "", "alias for --build-type")
	fs.StringVar(&buildPath, "build-path", "", "Dockerfile path, relative to the repository root")
	fs.StringVar(&buildPath, "dockerfile", "", "alias for --build-path")
	fs.StringVar(&baseDirectory, "base-directory", "", "build context directory, relative to the repository root (default: the root)")
	var static staticBuildFlags
	fs.StringVar(&static.Command, "build-command", "", "static sites: command that builds the site in a build container, e.g. \"npm run build\"")
	fs.StringVar(&static.Publish, "publish-dir", "", "static sites: directory the build writes, relative to the base directory, e.g. dist")
	fs.BoolVar(&static.Infer, "infer-build", false, "static sites: detect the framework and fill the build command and publish directory")
	fs.BoolFunc("spa", "static sites: serve index.html for unknown paths, --spa=false turns it off", func(v string) error {
		on := v != "false" && v != "0"
		static.SPA = &on
		return nil
	})
	fs.StringVar(&token, "token-secret", "", "personal access token for a private repo; empty on an update leaves the stored token unchanged")
	fs.StringVar(&triggerMode, "trigger-mode", "", "push or release (default: push); release deploys only on a tag push or a published release")
	wait := registerGitDeployWait(fs)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps git-source set <name> --repo-url URL [flags]\n\nConnects a repo for auto-deploy-on-push, or edits an existing\nconnection. On an edit only the flags you pass change. Multi-service fan-out (an app.yaml services: map) is\ndashboard-only; use \"apps deploy-spec\" from the CLI for that case.\n\nStatic sites can build before serving: --build-command and --publish-dir,\nor --infer-build to detect the framework and fill either one you omit.\nAdd --spa to serve index.html for unknown paths (--spa=false turns it off).\n\nWith --deploy the command waits for the deploy and uses the exit codes of\n\"apps deploys wait\"; --wait=false returns once the build starts. With --json\nthe result is the git source plus a \"deploy\" field.\n\nFlags:\n", prog))

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source set", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	fields := suppliedGitSourceFields(fs)
	if len(fields) == 0 && !static.Infer {
		_, _ = fmt.Fprintf(stderr, "%s: apps git-source set requires --repo-url, or flags naming the settings to change\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	buildOnly := onlyBuildFields(fields)
	if !buildOnly && static.Infer {
		return usageError(stderr, prog, "--infer-build needs a connected repo, connect first and then run it with the build flags only")
	}
	var waitTimeout time.Duration
	if deployNow && *wait.on {
		d, err := parseOpTimeout(*wait.timeout)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		waitTimeout = d
	}

	var gs gitSourceResource
	var err error
	if buildOnly {
		if gs, err = setGitSourceBuild(context.Background(), client, name, fields, static); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("set git source build for app %q: %w", name, err))
		}
	} else if gs, err = client.UpdateGitSource(context.Background(), name, fields); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set git source for app %q: %w", name, err))
	}

	gs, withheld := withholdWebhookSecret(gs, showSecret)
	w := &deployWaiter{prog: prog, client: client, name: name, timeout: waitTimeout, stdout: stdout, stderr: stderr, jsonOut: jsonOut, of: of, lookupEnv: lookupEnv}
	waiting := waitTimeout > 0
	// Machine output is one document, so it is printed after the deploy ends.
	deferred := waiting && !w.human()
	render := func(value any) int {
		if err := renderResult(stdout, of.Format, of.Query, value, func() {
			printGitSourceHuman(stdout, gs)
			printWebhookSecretNotice(stdout, prog, name, gs.WebhookSecret, withheld)
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	if !deferred {
		if code := render(gs); code != exitOK {
			return code
		}
	}
	switch {
	case !deployNow:
		return exitOK
	case !waiting:
		return startGitSourceDeploy(client, name, branch, stdout, stderr, jsonOut)
	}

	out, code, err := deployGitSourceAndWait(w, branch)
	doc := gitSourceSetDocument{gitSourceResource: gs, Deploy: &out}
	if err != nil {
		// The source is saved, so keep its document and report the failure inside it.
		if deferred {
			reportError(io.Discard, stderr, false, err)
			doc.Deploy, doc.DeployError = nil, err.Error()
		} else {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	if !deferred {
		printGitDeployOutcome(stdout, out, waitTimeout)
		return code
	}
	if rcode := render(doc); rcode != exitOK {
		return rcode
	}
	return code
}

// Rotate changes only the webhook secret and leaves repo and build config intact. The new secret is shown once.
func runAppsGitSourceRotateSecret(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source rotate-secret", "print the git source (including the new webhook_secret) as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps git-source rotate-secret <name> [flags]\n\nMints a fresh webhook secret without touching repo_url, branch, or build\nconfig. The old secret keeps verifying for the grace window\n(security.webhook_secret_grace, 24h by default, 0 turns it off); paste the\nnew one into the git provider's webhook settings before it ends.\n\nFlags:\n", prog))

	var revokeOld bool
	fs.BoolVar(&revokeOld, "revoke-old", false, "stop the previous secret verifying at once instead of keeping it for the grace window")
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source rotate-secret", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	gs, err := client.RotateGitSourceWebhookSecret(context.Background(), name, revokeOld)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rotate git source webhook secret for app %q: %w", name, err))
	}

	return writeResult(stdout, stderr, of, gs, func() {
		printGitSourceHuman(stdout, gs)
		_, _ = fmt.Fprintf(stdout, "webhook_secret: %s (shown once, will not be shown again)\n", gs.WebhookSecret)
		if gs.WebhookSecretGraceUntil != "" {
			_, _ = fmt.Fprintf(stdout, "old secret valid until: %s\n", gs.WebhookSecretGraceUntil)
		}
	})
}

func runAppsGitSourceDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps git-source delete <name> [flags]\n\nDisconnects an app's repo: pushes stop triggering an auto-deploy.\n\nFlags:\n", prog))
	removeWebhook := fs.Bool("remove-webhook", false, "also remove the webhook that was added to the repository; one added by hand stays")

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source delete", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	payload := map[string]any{"deleted": true}
	var results []apiclient.RemovalResult
	var err error
	if *removeWebhook {
		if results, err = client.DeleteGitSourceAndWebhook(context.Background(), name); err == nil {
			payload["cleanup"] = results
		}
	} else {
		err = client.DeleteGitSource(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete git source for app %q: %w", name, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, payload, func() {
		_, _ = fmt.Fprintf(stdout, "git source disconnected for app %q\n", name)
		printRemovalResults(stdout, results)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return cleanupExitCode(results)
}

func printGitSourceHuman(out io.Writer, gs gitSourceResource) {
	_, _ = fmt.Fprintf(out, "app:            %s\n", gs.ServiceName)
	_, _ = fmt.Fprintf(out, "repo_url:       %s\n", gs.RepoURL)
	_, _ = fmt.Fprintf(out, "branch:         %s\n", gs.Branch)
	_, _ = fmt.Fprintf(out, "build_type:     %s\n", gs.BuildType)
	if gs.BuildPath != "" {
		_, _ = fmt.Fprintf(out, "build_path:     %s\n", gs.BuildPath)
	}
	printResolvedBuild(out, gs)
	_, _ = fmt.Fprintf(out, "trigger_mode:   %s\n", gs.TriggerMode)
	_, _ = fmt.Fprintf(out, "has_token:      %t\n", gs.HasToken)
	_, _ = fmt.Fprintf(out, "webhook_url:    %s\n", gs.WebhookURL)
	printGitSourceReliability(out, gs)
	_, _ = fmt.Fprintf(out, "preview_enabled: %t\n", gs.PreviewEnabled)
	_, _ = fmt.Fprintf(out, "post_pr_comments: %t\n", gs.PostPRComments)
	_, _ = fmt.Fprintf(out, "report_status:  %t\n", gs.ReportStatus)
	if len(gs.DeployPaths) > 0 {
		_, _ = fmt.Fprintf(out, "deploy_paths:   %s\n", strings.Join(gs.DeployPaths, ", "))
	}
	if len(gs.DeployPathsIgnore) > 0 {
		_, _ = fmt.Fprintf(out, "deploy_paths_ignore: %s\n", strings.Join(gs.DeployPathsIgnore, ", "))
	}
}

func runAppsGitSourceRegisterWebhook(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source register-webhook", "print the git source as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps git-source register-webhook <name> [flags]\n\nRegisters the push webhook on the provider that hosts the repository, using\nthe connected provider app. Use it after a failed registration or after\nsetting the public URL. Exits non-zero when it still fails.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source register-webhook", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	gs, err := client.RegisterGitSourceWebhook(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("register git source webhook for app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, gs, func() { printGitSourceHuman(stdout, gs) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if gs.WebhookRegistration == nil || gs.WebhookRegistration.State != "registered" {
		return exitCheckFailed
	}
	return exitOK
}

// printGitSourceReliability prints what a missed webhook would hinge on: an
// unreachable webhook address, a failed registration, and the poller's state.
func printGitSourceReliability(out io.Writer, gs gitSourceResource) {
	switch gs.WebhookURLWarning {
	case "private_address":
		_, _ = fmt.Fprintln(out, "warning:        the webhook address is private or local, git hosts cannot reach it; set a public URL (dashboard: Fix) and register the webhook again")
	case "no_public_url":
		_, _ = fmt.Fprintln(out, "warning:        no public address is configured, git hosts have no webhook address to call")
	}
	if r := gs.WebhookRegistration; r != nil {
		line := "webhook:        " + r.State
		if r.Error != "" {
			line += " (" + r.Error + ")"
		}
		if r.MissingPermission != "" {
			line += "\n                grant the permission: " + r.MissingPermission
		}
		_, _ = fmt.Fprintln(out, line)
	}
	if p := gs.Poll; p != nil {
		switch {
		case !p.Enabled:
			_, _ = fmt.Fprintln(out, "poll:           off")
		case p.LastPolledAt != nil:
			_, _ = fmt.Fprintf(out, "poll:           last checked %s\n", p.LastPolledAt.Format("2006-01-02 15:04:05Z07:00"))
		default:
			_, _ = fmt.Fprintln(out, "poll:           not checked yet")
		}
		if p.Error != "" {
			_, _ = fmt.Fprintf(out, "poll_error:     %s\n", p.Error)
		}
	}
}

// withholdWebhookSecret drops the one-time webhook secret from gs unless show is set, and reports whether one was dropped.
func withholdWebhookSecret(gs gitSourceResource, show bool) (gitSourceResource, bool) {
	if show || gs.WebhookSecret == "" {
		return gs, false
	}
	gs.WebhookSecret = ""
	return gs, true
}

// printWebhookSecretNotice shows the secret when it was asked for, or points at the rotate command when it was withheld.
func printWebhookSecretNotice(w io.Writer, prog, name, secret string, withheld bool) {
	switch {
	case secret != "":
		_, _ = fmt.Fprintf(w, "webhook_secret: %s (shown once, will not be shown again)\n", secret)
	case withheld:
		_, _ = fmt.Fprintf(w, "webhook secret not shown. To paste one into the git provider, run: %s apps git-source webhook %s --rotate\n", prog, name)
	}
}
