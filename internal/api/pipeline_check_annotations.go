package api

import (
	"context"
	"path"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	annotationPathMax = 300
	// jobWorkspacePrefix is where a job's checkout is mounted, so absolute paths under it are repository paths.
	jobWorkspacePrefix = "/workspace/"
)

// sourceLocation matches file:line. The extension list keeps host:port pairs out.
var sourceLocation = lazyre.New(`(?:^|[\s("'\[]|file://)([\w.@+/-]+\.(?:go|py|jsx?|tsx?|mjs|cjs|mts|cts|vue|svelte|rb|php|rs|java|kt|scala|groovy|exs?|swift|dart|lua|cc?|cpp|hh?|hpp)):(\d{1,7})\b`)

// vendoredDirs hold third party code, where a stack frame says nothing about the pull request.
var vendoredDirs = []string{"node_modules", "vendor", "site-packages", "dist-packages"}

// testFailureAnnotations places failed tests on source lines, under the same
// quoting rule as the check summary because names and messages are test output.
func (rt *Router) testFailureAnnotations(ctx context.Context, repo string, run store.PipelineRun, r store.PipelineTestReport, private func() bool) []githubapp.CheckAnnotation {
	// ref: c93160b2ffdd
	limit := min(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPipelineReportCheckFailures), githubapp.MaxCheckAnnotations)
	if !testFailuresQuotable(run, r, limit, private) {
		return nil
	}
	var out []githubapp.CheckAnnotation
	for _, f := range r.Failures {
		if len(out) >= limit {
			break
		}
		file, line, ok := failureLocation(repo, f)
		if !ok {
			continue
		}
		msg, _, _ := strings.Cut(strings.TrimSpace(firstNonEmptyStr(f.Message, f.Detail)), "\n")
		out = append(out, githubapp.CheckAnnotation{
			Path: file, StartLine: line, EndLine: line, Level: "failure",
			Title:   excerptLine(strings.TrimSpace(f.Class + " " + f.Name)),
			Message: firstNonEmptyStr(excerptLine(msg), "Test failed"),
		})
	}
	return out
}

// failureLocation finds the first file:line in a failure that maps to a repository path.
func failureLocation(repo string, f store.PipelineTestFailure) (string, int, bool) {
	for _, text := range []string{f.Detail, f.Message} {
		for _, m := range sourceLocation.FindAllStringSubmatch(text, -1) {
			line, err := strconv.Atoi(m[2])
			if err != nil || line < 1 {
				continue
			}
			if file, ok := repoPath(repo, f.Class, m[1]); ok {
				return file, line, true
			}
		}
	}
	return "", 0, false
}

// repoPath turns a path from test output into one relative to the repository
// root, or reports false when it cannot be inside it.
func repoPath(repo, class, file string) (string, bool) {
	file = path.Clean(strings.TrimPrefix(file, jobWorkspacePrefix))
	if path.IsAbs(file) || strings.HasPrefix(file, "../") || len(file) > annotationPathMax {
		return "", false
	}
	for _, part := range strings.Split(file, "/") {
		for _, dir := range vendoredDirs {
			if part == dir {
				return "", false
			}
		}
	}
	if strings.Contains(file, "/") {
		return file, true
	}
	switch path.Ext(file) {
	case ".go":
		// Go prints the base name only, the package path in the class says where it is.
		dir, ok := goPackageDir(repo, class)
		if !ok {
			return "", false
		}
		file = path.Join(dir, file)
		return file, !strings.HasPrefix(file, "../") && len(file) <= annotationPathMax
	case ".java", ".kt", ".scala", ".groovy":
		// JVM frames carry no directory and the source root is unknown.
		return "", false
	}
	return file, true
}

// goPackageDir maps an import path under the connected repository to its directory.
func goPackageDir(repo, pkg string) (string, bool) {
	_, rest, ok := strings.Cut(pkg, "/")
	if !ok || repo == "" || len(rest) < len(repo) || !strings.EqualFold(rest[:len(repo)], repo) {
		return "", false
	}
	rest = rest[len(repo):]
	if rest != "" && rest[0] != '/' {
		return "", false
	}
	rest = strings.TrimPrefix(rest, "/")
	// A major version suffix is part of the module path, not a directory.
	if first, tail, _ := strings.Cut(rest, "/"); len(first) > 1 && first[0] == 'v' {
		if _, err := strconv.Atoi(first[1:]); err == nil {
			rest = tail
		}
	}
	return rest, true
}
