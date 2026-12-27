package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/selfupgrade"
)

const (
	envReleaseAPIURL    = "LEVELRAIL_RELEASE_API_URL"
	envReleaseBaseURL   = "LEVELRAIL_RELEASE_BASE_URL"
	envChannel          = "LEVELRAIL_CHANNEL"
	envInsecureMirror   = "LEVELRAIL_INSECURE_MIRROR"
	envNoUpdateCheck    = "LEVELRAIL_NO_UPDATE_CHECK"
	envUpdateCheckDays  = "LEVELRAIL_UPDATE_CHECK_DAYS"
	envUpdateHintWaitMS = "LEVELRAIL_UPDATE_HINT_WAIT_MS"
	// envUpdateNotices seeds cli.update_notices; set to off to silence update notices.
	envUpdateNotices     = "LEVELRAIL_CLI_UPDATE_NOTICES"
	envUpdateNoticeHours = "LEVELRAIL_CLI_UPDATE_NOTICE_HOURS"

	defaultReleaseAPIURL     = "https://api.github.com"
	defaultUpdateCheckDays   = 7
	defaultUpdateHintWaitMS  = 750
	defaultUpdateNoticeHours = 24
	updateHTTPTimeout        = 10 * time.Minute
	tufCacheDirName          = "sigstore-tuf"
)

// Seams for tests: the running executable's path and the signature check.
var (
	updateExePath = cliupdate.ExecutablePath
	updateVerify  func(ctx context.Context, checksumsPath, bundlePath string) (string, error)
)

type managedReport struct {
	Action  string `json:"action"`
	Method  string `json:"install_method"`
	Command string `json:"upgrade_command"`
	Version string `json:"version,omitempty"`
}

// updateRunUpgrade is a test seam for the package manager call.
var updateRunUpgrade = cliupdate.RunUpgrade

// runManagedUpdate never swaps the binary itself: it prints the package manager
// command and runs it only after a yes or an interactive confirmation.
func runManagedUpdate(prog, method, exe, target string, dryRun, yes bool, format outputFormat, query string, jsonOut bool, stdout, stderr io.Writer) int {
	spec := "latest"
	if target != "" {
		if !selfupgrade.ValidTag(target) {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("update: refusing unsafe release tag %q", target))
		}
		spec = strings.TrimPrefix(target, "v")
	}
	argv := cliupdate.UpgradeArgv(method, spec)
	cmdline := cliupdate.UpgradeCommand(method, prog)
	if argv != nil {
		cmdline = strings.Join(argv, " ")
	}
	report := managedReport{Action: "managed", Method: method, Command: cmdline}
	show := func() {
		_, _ = fmt.Fprintf(stdout, "%s was installed with %s, so it is not replaced in place. Upgrade with: %s\n", prog, method, cmdline)
	}
	if argv == nil || dryRun {
		return renderUpdate(stdout, stderr, format, query, report, show)
	}
	if !yes {
		if !stdinIsTerminal() {
			return renderUpdate(stdout, stderr, format, query, report, show)
		}
		_, _ = fmt.Fprintf(stderr, "Run %q to upgrade? [y/N] ", cmdline)
		line, _ := bufio.NewReader(stdinSource).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return renderUpdate(stdout, stderr, format, query, report, show)
		}
	}
	if err := updateRunUpgrade(context.Background(), argv, stderr, stderr); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update: %w", err))
	}
	report.Action = "updated"
	if v, err := cliupdate.InstalledVersion(context.Background(), exe); err == nil {
		report.Version = v
	}
	return renderUpdate(stdout, stderr, format, query, report, func() {
		if report.Version != "" {
			_, _ = fmt.Fprintf(stdout, "upgraded with %s, now at %s\n", cmdline, report.Version)
			return
		}
		_, _ = fmt.Fprintf(stdout, "upgraded with %s\n", cmdline)
	})
}

type updateCheckReport struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
}

// runUpdate checks for a newer CLI release, or replaces this executable with a verified one.
func runUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "only report whether a newer release exists, change nothing")
	target := fs.String("version", "", "release tag to install, also allows a downgrade (default: latest)")
	dryRun := fs.Bool("dry-run", false, "show what would change without downloading or replacing anything")
	channel := fs.String("channel", "", "release channel: stable or beta (default: $"+envChannel+", else stable with a prerelease fallback)")
	exitCode := fs.Bool("exit-code", false, "with --check, exit 10 when an update is available")
	force := fs.Bool("force", false, "replace the binary even when a package manager owns it")
	rollback := fs.Bool("rollback", false, "go back to the binary the last update kept")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	jsonOut := fs.Bool("json", false, "print the result as JSON to stdout and nothing else")
	outputFlag, queryFlag := bindOutputQueryFlags(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, updateUsage(prog)) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, err := resolveOutputFormat(*jsonOut, *outputFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, err)
		return exitValidation
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: update takes no arguments, got %q\n", prog, fs.Arg(0))
		return exitUsage
	}
	if *rollback && (*check || *target != "" || *channel != "") {
		_, _ = fmt.Fprintf(stderr, "%s: --rollback cannot be combined with --check, --version or --channel\n", prog)
		return exitUsage
	}
	if *rollback {
		return runUpdateRollback(prog, *dryRun, *force, *yes, format, *queryFlag, *jsonOut, stdout, stderr, lookupEnv)
	}
	src, err := updateSource(lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	if *channel != "" {
		src.Channel = *channel
	}
	current := localVersionInfo().Version

	if *check {
		latest, err := src.Latest(context.Background())
		if err != nil {
			return reportError(stdout, stderr, *jsonOut, fmt.Errorf("check for updates: %w", err))
		}
		report := updateCheckReport{Current: current, Latest: latest, UpdateAvailable: cliupdate.Newer(current, latest)}
		exe, _ := updateExePath()
		method := cliupdate.DetectMethod(exe, lookupEnv)
		code := renderUpdate(stdout, stderr, format, *queryFlag, report, func() { printUpdateCheck(stdout, prog, report, method) })
		if code == exitOK && *exitCode && report.UpdateAvailable {
			return exitUpdateAvail
		}
		return code
	}

	exe, err := updateExePath()
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	method := cliupdate.DetectMethod(exe, lookupEnv)
	if cliupdate.PackageManaged(method) {
		return runManagedUpdate(prog, method, exe, *target, *dryRun, *yes, format, *queryFlag, *jsonOut, stdout, stderr)
	}
	opts := cliupdate.Options{
		Source: src, Current: current, Target: *target, DryRun: *dryRun, Force: *force, ExePath: exe,
		Verify: updateVerify,
	}
	if dir, derr := configDir(prog); derr == nil {
		opts.TUFCacheDir = filepath.Join(dir, tufCacheDirName)
	}
	if !*yes {
		opts.Confirm = func(cur, tgt string) error { return confirmUpdate(stderr, prog, cur, tgt) }
	}
	unlock, err := cliupdate.LockSwap(exe)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("update: %w", err))
	}
	res, err := cliupdate.Update(context.Background(), opts)
	unlock()
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("update: %w", err))
	}
	return renderUpdate(stdout, stderr, format, *queryFlag, res, func() {
		if res.Action != cliupdate.ActionUpToDate && res.Action != cliupdate.ActionWouldApply {
			printUpdateLogo(prog, res.Target, stdout, lookupEnv)
		}
		printUpdateResult(stdout, res)
	})
}

// runUpdateRollback restores the binary the last update kept. Package manager installs are told
// the manager's own command instead, since the manager owns that file.
func runUpdateRollback(prog string, dryRun, force, yes bool, format outputFormat, query string, jsonOut bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	exe, err := updateExePath()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if method := cliupdate.DetectMethod(exe, lookupEnv); cliupdate.PackageManaged(method) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update: %s was installed with %s, so roll back with that tool (for example: %s %s@<previous>)", prog, method, method, prog))
	}
	opts := cliupdate.RollbackOptions{Current: localVersionInfo().Version, DryRun: dryRun, Force: force, ExePath: exe}
	if !yes {
		opts.Confirm = func(cur, tgt string) error { return confirmRollback(stderr, prog, cur, tgt) }
	}
	unlock, err := cliupdate.LockSwap(exe)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update: %w", err))
	}
	res, err := cliupdate.Rollback(context.Background(), opts)
	unlock()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update: %w", err))
	}
	if res.Action == cliupdate.ActionRolledBack {
		if dir, derr := configDir(prog); derr == nil {
			cliupdate.HoldVersion(dir, res.Current)
		}
	}
	return renderUpdate(stdout, stderr, format, query, res, func() { printUpdateResult(stdout, res) })
}

func confirmRollback(stderr io.Writer, prog, current, target string) error {
	if ciMode {
		return newValidationError("%s update --rollback needs confirmation but CI mode never prompts: pass --yes", prog)
	}
	_, _ = fmt.Fprintf(stderr, "Roll %s back from %s to %s? [y/N] ", prog, current, target)
	line, _ := bufio.NewReader(stdinSource).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return errors.New("cancelled, nothing changed")
	}
	return nil
}

func renderUpdate(stdout, stderr io.Writer, format outputFormat, query string, data any, table func()) int {
	if err := renderResult(stdout, format, query, data, table); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// updateSource resolves the release repo and asset for this build from the brand config and env.
func updateSource(lookupEnv func(string) (string, bool)) (cliupdate.Source, error) {
	b, err := brand.LoadEmbedded()
	if err != nil {
		return cliupdate.Source{}, fmt.Errorf("load release settings: %w", err)
	}
	repo := b.RepoSlug()
	if repo == "" {
		return cliupdate.Source{}, errors.New("no release repository is configured")
	}
	env := func(k, def string) string {
		if v, ok := lookupEnv(k); ok && v != "" {
			return v
		}
		return def
	}
	insecure, _ := lookupEnv(envInsecureMirror)
	return cliupdate.Source{
		Channel:      env(envChannel, ""),
		Repo:         repo,
		APIBase:      env(envReleaseAPIURL, defaultReleaseAPIURL),
		DownloadBase: env(envReleaseBaseURL, "https://github.com/"+repo+"/releases/download"),
		Asset:        cliupdate.Asset(b.BinaryName+"-cli", runtime.GOOS, runtime.GOARCH),
		Client:       &http.Client{Timeout: updateHTTPTimeout},
		AllowHTTP:    insecure == "1",
	}, nil
}

func confirmUpdate(stderr io.Writer, prog, current, target string) error {
	if ciMode {
		return newValidationError("%s update needs confirmation but CI mode never prompts: pass --yes", prog)
	}
	_, _ = fmt.Fprintf(stderr, "Replace %s %s with %s? [y/N] ", prog, current, target)
	line, _ := bufio.NewReader(stdinSource).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return errors.New("cancelled, nothing changed")
	}
	return nil
}

func printUpdateCheck(out io.Writer, prog string, r updateCheckReport, method string) {
	_, _ = fmt.Fprintf(out, "current: %s\n", r.Current)
	latest := r.Latest
	if latest == "" {
		latest = "none published"
	}
	_, _ = fmt.Fprintf(out, "latest:  %s\n", latest)
	switch {
	case r.UpdateAvailable:
		_, _ = fmt.Fprintf(out, "an update is available. Run: %s\n", cliupdate.UpgradeCommand(method, prog))
	case r.Current == "dev":
		_, _ = fmt.Fprintln(out, "this is a development build, so it is not compared with releases")
	default:
		_, _ = fmt.Fprintln(out, "up to date")
	}
}

func printUpdateResult(out io.Writer, r cliupdate.Result) {
	switch r.Action {
	case cliupdate.ActionUpToDate:
		_, _ = fmt.Fprintf(out, "already at %s, nothing to do\n", r.Current)
	case cliupdate.ActionWouldApply:
		_, _ = fmt.Fprintf(out, "would replace %s: %s to %s (asset %s). Nothing was changed.\n", r.Path, r.Current, r.Target, r.Asset)
	case cliupdate.ActionWouldRollback:
		_, _ = fmt.Fprintf(out, "would roll %s back from %s to %s using %s. Nothing was changed.\n", r.Path, r.Current, r.Target, r.Backup)
	case cliupdate.ActionRolledBack:
		_, _ = fmt.Fprintf(out, "rolled %s back from %s to %s\n", r.Path, r.Current, r.Target)
		printAliasLine(out, r)
	default:
		_, _ = fmt.Fprintf(out, "updated %s: %s to %s\nverified: %s\n", r.Path, r.Current, r.Target, r.Verification)
		if r.Backup != "" {
			_, _ = fmt.Fprintf(out, "previous binary kept at %s. Roll back with: update --rollback\n", r.Backup)
		}
		printAliasLine(out, r)
	}
}

func printAliasLine(out io.Writer, r cliupdate.Result) {
	if r.Alias != "" {
		_, _ = fmt.Fprintf(out, "refreshed %s\n", r.Alias)
	}
}

// updateIntervalDays reads the hint interval from env; 0 or less disables it.
func updateIntervalDays(lookupEnv func(string) (string, bool)) int {
	if v, ok := lookupEnv(envUpdateCheckDays); ok && strings.TrimSpace(v) != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return defaultUpdateCheckDays
}

func updateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s update --check [--exit-code] [flags]   (self-update is an alias)
  %[1]s update [--version TAG] [--dry-run] [--yes] [flags]
  %[1]s update --rollback [--dry-run] [--yes]

--check reports the current version, the latest release and whether an update
is available. It always exits 0 when the check itself worked, even if you are
out of date.

Without --check, downloads the release for this OS and arch, verifies its
checksum and Sigstore signature, then replaces this executable. If the
signature or checksum cannot be verified, nothing is changed. The new binary
is run once (version only) before the swap. Needs write access to the directory
holding this executable: if it is managed by a package manager or owned by
root, update it that way or re-run with sudo.

Flags:
  --check                  only report whether a newer release exists
  --version string         release tag to install, also allows a downgrade (default: latest)
  --dry-run                show what would change without downloading or replacing anything
  --channel string         stable or beta (default: $LEVELRAIL_CHANNEL, else stable with a prerelease fallback)
  --exit-code              with --check, exit 10 when an update is available (0 when current)
  --force                  replace the binary even when a package manager owns it
  --rollback               go back to the binary the last update kept (<executable>.bak); the lrail link is refreshed too
  --yes                    do not ask for confirmation (required in CI mode or without a terminal)
  --json                   print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help

Environment:
  %[2]s   releases API base (default %[3]s)
  %[4]s  asset download base (default: the release repo's GitHub releases)
  %[5]s        days between automatic "newer release" hints, 0 disables (default %[6]d)
  %[7]s         set to 1 to turn the hint off
`, prog, envReleaseAPIURL, defaultReleaseAPIURL, envReleaseBaseURL, envUpdateCheckDays, defaultUpdateCheckDays, envNoUpdateCheck)
}
