package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
)

// ciGateUnreadableHint explains the 422 the API answers when no CI reader can be built for the app's source.
const ciGateUnreadableHint = `The CI gate needs a GitHub App or GitLab connection that can read this repository's checks.
It cannot work when the source is an SSH or plain http repository URL, Gitea, Bitbucket,
or a GitHub repository without the GitHub App installed. Connect the repository through a
GitHub App or a GitLab connection, then turn the gate on again.
`

// isCIGateUnreadable is true for the 422 the API answers when the gate cannot read the source's CI status.
func isCIGateUnreadable(err error) bool {
	var apiErr *apiclient.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnprocessableEntity
}

// runAppsGitSourceSettings sets an app's push path filters and forge status
// reporting. Only the flags given change; --paths and --paths-ignore replace
// the whole list, and an empty value clears it.
func runAppsGitSourceSettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source settings", "print the settings as JSON to stdout and nothing else", stderr)
	var paths, ignore csvListFlag
	var report, waitCI bool
	var ciChecks csvListFlag
	var tagPattern, branchPattern string
	var submodules, lfs, depFilter bool
	var fromFile, service string
	fs.StringVar(&fromFile, "from-file", "", "set the paths from build.watchPaths and build.watchPathsIgnore of an app.yaml file")
	fs.StringVar(&service, "service", "", "with --from-file: which service to read, when the file declares several")
	fs.BoolVar(&depFilter, "dependency-filter", false, "skip pushes that change nothing this app depends on, read from pnpm, npm, yarn or go.work manifests; deploys whenever unsure")
	fs.Var(&paths, "paths", "deploy only when a push changes a file matching these globs (comma separated, ** supported); empty clears the filter")
	fs.Var(&ignore, "paths-ignore", "skip the deploy when every changed file matches these globs (comma separated); empty clears the filter")
	fs.BoolVar(&report, "report-status", true, "post deploy and pipeline state back to the git forge (GitHub Deployments and commit statuses)")
	fs.BoolVar(&waitCI, "wait-for-ci", false, "hold a push deploy until the commit's CI checks pass (GitHub and GitLab); a failure or timeout skips the deploy")
	fs.Var(&ciChecks, "ci-check", "check the deploy waits for (repeatable): the GitHub check name or the GitLab job name; none means every check on the commit. A GitLab job that was skipped or is allowed to fail (allow_failure) fails the gate when named here")
	fs.StringVar(&tagPattern, "tag-pattern", "", "release mode: deploy only tags matching these globs (comma separated, * stops at /, ** crosses it, ! excludes and always wins); empty keeps every tag")
	fs.StringVar(&branchPattern, "branch-pattern", "", "push mode: deploy pushes to branches matching these globs instead of only the configured branch (same syntax, e.g. main,release/*,!release/old); empty keeps the configured branch. An eligible branch deploy runs first and ignores this pattern, and the poller is off while it is set")
	fs.BoolVar(&submodules, "submodules", false, "fetch git submodules (https only, within the git.submodules_* runtime limits) before each build")
	fs.BoolVar(&lfs, "lfs", false, "replace git LFS pointer files with their objects before each build (downloads only from the repository host or git.lfs_hosts)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps git-source settings <name> [flags]\n\nSets which pushes deploy by the files they changed, and whether deploy and\npipeline state is reported back to the git forge, and which tags or branches\ntrigger a deploy (--tag-pattern, --branch-pattern), and whether builds fetch\nsubmodules and LFS objects (--submodules, --lfs). Only the flags you pass\nchange. The server kill switch APP_GIT_STATUS_ENABLED=false turns reporting\noff for every app.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps git-source settings", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	var req apiclient.SetGitDeploySettingsRequest
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "paths":
			v := []string(paths)
			req.DeployPaths = &v
		case "paths-ignore":
			v := []string(ignore)
			req.DeployPathsIgnore = &v
		case "report-status":
			req.ReportStatus = &report
		case "wait-for-ci":
			req.WaitForCI = &waitCI
		case "ci-check":
			v := []string(ciChecks)
			req.CIRequiredChecks = &v
		case "tag-pattern":
			req.TagPattern = &tagPattern
		case "branch-pattern":
			req.BranchPattern = &branchPattern
		case "submodules":
			req.FetchSubmodules = &submodules
		case "lfs":
			req.FetchLFS = &lfs
		case "dependency-filter":
			req.DependencyFilter = &depFilter
		}
	})
	if fromFile != "" {
		if req.DeployPaths != nil || req.DeployPathsIgnore != nil {
			_, _ = fmt.Fprintf(stderr, "%s: --from-file cannot be combined with --paths or --paths-ignore\n", prog)
			return exitUsage
		}
		watch, ignored, err := watchPathsFromFile(fromFile, service)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		req.DeployPaths, req.DeployPathsIgnore = &watch, &ignored
	}
	if req.DeployPaths == nil && req.DeployPathsIgnore == nil && req.ReportStatus == nil && req.WaitForCI == nil && req.CIRequiredChecks == nil && req.TagPattern == nil && req.BranchPattern == nil && req.FetchSubmodules == nil && req.FetchLFS == nil && req.DependencyFilter == nil {
		_, _ = fmt.Fprintf(stderr, "%s: apps git-source settings needs --paths, --paths-ignore, --report-status, --wait-for-ci, --ci-check, --tag-pattern, --branch-pattern, --submodules, --lfs, --dependency-filter or --from-file\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	got, err := client.SetGitDeploySettings(context.Background(), name, req)
	if err != nil {
		if req.WaitForCI != nil && *req.WaitForCI && isCIGateUnreadable(err) {
			_, _ = fmt.Fprint(stderr, ciGateUnreadableHint)
		}
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set git source settings for app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, got, func() {
		_, _ = fmt.Fprintf(stdout, "deploy_paths:        %s\n", strings.Join(got.DeployPaths, ", "))
		_, _ = fmt.Fprintf(stdout, "deploy_paths_ignore: %s\n", strings.Join(got.DeployPathsIgnore, ", "))
		_, _ = fmt.Fprintf(stdout, "report_status:       %t\n", got.ReportStatus)
		_, _ = fmt.Fprintf(stdout, "dependency_filter:   %t\n", got.DependencyFilter)
		_, _ = fmt.Fprintf(stdout, "wait_for_ci:         %t\n", got.WaitForCI)
		_, _ = fmt.Fprintf(stdout, "ci_required_checks:  %s\n", strings.Join(got.CIRequiredChecks, ", "))
		_, _ = fmt.Fprintf(stdout, "tag_pattern:         %s\n", strings.ReplaceAll(got.TagPattern, "\n", ", "))
		_, _ = fmt.Fprintf(stdout, "branch_pattern:      %s\n", strings.ReplaceAll(got.BranchPattern, "\n", ", "))
		_, _ = fmt.Fprintf(stdout, "fetch_submodules:    %t\n", got.FetchSubmodules)
		_, _ = fmt.Fprintf(stdout, "fetch_lfs:           %t\n", got.FetchLFS)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// csvListFlag is a string list flag that accepts comma separated values and
// may be repeated. Commas inside {a,b} alternatives do not split. An empty
// value yields an empty (non-nil) list.
type csvListFlag []string

func (l *csvListFlag) String() string { return strings.Join(*l, ",") }

func (l *csvListFlag) Set(v string) error {
	if *l == nil {
		*l = csvListFlag{}
	}
	for _, part := range splitOutsideBraces(v) {
		if part = strings.TrimSpace(part); part != "" {
			*l = append(*l, part)
		}
	}
	return nil
}

// splitOutsideBraces splits s on commas that are not inside {...}.
func splitOutsideBraces(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}

// watchPathsFromFile reads one service's watch paths out of an app.yaml.
func watchPathsFromFile(path, service string) (watch, ignored []string, err error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied CLI flag
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	fileSpec, err := spec.Parse(data)
	if err != nil {
		return nil, nil, newValidationError("parse %s: %v", path, err)
	}
	key, err := selectService(fileSpec, service)
	if err != nil {
		return nil, nil, err
	}
	build := fileSpec.Services[key].Build
	if len(build.WatchPaths) == 0 && len(build.WatchPathsIgnore) == 0 {
		return nil, nil, newValidationError("service %q in %s declares no build.watchPaths or build.watchPathsIgnore", key, path)
	}
	return append([]string{}, build.WatchPaths...), append([]string{}, build.WatchPathsIgnore...), nil
}
