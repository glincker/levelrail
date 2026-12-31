package main

import (
	"context"
	"fmt"
	"io"
	"runtime/debug"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/version"
)

const (
	unknownBuildInfo = "unknown"
	shortCommitLen   = 12
)

// versionFromFlag marks --version and -v, which scripts parse, so they never show the logo.
var versionFromFlag bool

type cliVersionInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
}

type versionReport struct {
	CLI           cliVersionInfo   `json:"cli"`
	Server        *updatesResource `json:"server,omitempty"`
	ServerMatches *bool            `json:"server_matches,omitempty"`
}

// runVersion prints the CLI's own build info offline; only --server touches the network.
func runVersion(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "--check" {
		return runUpdate(prog, args, stdout, stderr, lookupEnv)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "version", "print version info as JSON to stdout and nothing else", stderr)
	serverFlag := fs.Bool("server", false, "also query the control plane for its running version and latest release")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, versionUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	report := versionReport{CLI: localVersionInfo()}
	if *serverFlag {
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		updates, err := client.GetUpdates(context.Background())
		if err != nil {
			serverURL := resolveAPIURL(apiURLFlag, lookupEnv, prog, resolveProfile(profileFlag, lookupEnv))
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("could not reach %s: %w", serverURL, err))
		}
		updates.CurrentVersion = apiclient.CleanServerVersion(updates.CurrentVersion)
		matches := updates.CurrentVersion == report.CLI.Version
		report.Server = &updates
		recordServerVersion(prog, resolveAPIURL(apiURLFlag, lookupEnv, prog, resolveProfile(profileFlag, lookupEnv)), updates.CurrentVersion)
		report.ServerMatches = &matches
	}

	if err := renderResult(stdout, of.Format, of.Query, report, func() {
		ctx := clistyle.CtxVersion
		if versionFromFlag {
			ctx = clistyle.CtxVersionFlg
		}
		printLogo(stdout, lookupEnv, clistyle.LogoState{Context: ctx, JSON: jsonOut})
		printVersionHuman(stdout, report)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if report.Server != nil && of.Format != outputJSON && cliupdate.MinorBehind(report.CLI.Version, report.Server.CurrentVersion) {
		exe, _ := updateExePath()
		method := cliupdate.DetectMethod(exe, lookupEnv)
		_, _ = fmt.Fprintf(stderr, "The server runs %s, newer than this CLI (%s). Run: %s\n", report.Server.CurrentVersion, report.CLI.Version, cliupdate.UpgradeCommand(method, prog))
	}
	if report.Server != nil && of.Format != outputJSON && serverOlder(report.CLI.Version, report.Server.CurrentVersion) {
		upgrade := nextCommand(prog, "upgrade")
		if isLocalVMURL(strings.TrimRight(resolveAPIURL(apiURLFlag, lookupEnv, prog, resolveProfile(profileFlag, lookupEnv)), "/")) {
			upgrade = vmCommand(prog, "upgrade", lookupEnv)
		}
		_, _ = fmt.Fprintf(stderr, "The server runs %s, older than this CLI (%s). Run: %s\n", report.Server.CurrentVersion, report.CLI.Version, upgrade)
	}
	return exitOK
}

// serverOlder is false unless both sides are release builds.
func serverOlder(cli, server string) bool {
	return releaseVersion.MatchString(cli) && releaseVersion.MatchString(server) && cliupdate.Newer(server, cli)
}

// localVersionInfo reads the ldflags version and the VCS stamp Go embeds at build time.
func localVersionInfo() cliVersionInfo {
	info := cliVersionInfo{Version: version.Version, Commit: unknownBuildInfo, BuildDate: unknownBuildInfo}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return info
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			info.Commit = s.Value
		case "vcs.time":
			info.BuildDate = s.Value
		}
	}
	if len(info.Commit) > shortCommitLen {
		info.Commit = info.Commit[:shortCommitLen]
	}
	return info
}

// displayCLIVersion makes an unstamped source build readable instead of "dev / unknown".
func displayCLIVersion(c cliVersionInfo) string {
	if c.Version != "dev" {
		return c.Version
	}
	if c.Commit != unknownBuildInfo {
		return "dev (source build at " + c.Commit + ")"
	}
	return "dev (source build, no release version stamped)"
}

func printVersionHuman(out io.Writer, r versionReport) {
	_, _ = fmt.Fprintf(out, "cli version:      %s\n", displayCLIVersion(r.CLI))
	_, _ = fmt.Fprintf(out, "commit:           %s\n", r.CLI.Commit)
	_, _ = fmt.Fprintf(out, "built:            %s\n", r.CLI.BuildDate)
	if r.Server == nil {
		return
	}
	_, _ = fmt.Fprintln(out)
	printUpdatesHuman(out, *r.Server)
	match := "no"
	if r.ServerMatches != nil && *r.ServerMatches {
		match = "yes"
	}
	_, _ = fmt.Fprintf(out, "matches cli:       %s\n", match)
}

func versionUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s version [flags]

Shows this CLI's version, commit and build date. Runs offline: no server,
login or config is needed.

With --server, also asks the control plane for its running version, whether
it matches this CLI, and whether a newer release has been published to
github.com/glincker/levelrail. Fails if the server cannot be reached.

Flags:
  --check                  shortcut for "update --check" (must come first; takes its flags)
  --server                 also query the control plane (opt-in)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string         control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string         named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                   print version info as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
