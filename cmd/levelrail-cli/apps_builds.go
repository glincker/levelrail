package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// Builds are async like webhook deploys: the response is a deploy attempt id, and progress shows in deploys history.
func runAppsBuilds(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsBuildsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsBuildsUsage(prog))
		return exitOK
	case "trigger":
		return runAppsBuildsTrigger(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps builds subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsBuildsUsage(prog))
		return exitUsage
	}
}

func appsBuildsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps builds trigger <name> --repo URL --ref REF [flags]

Builds an image from a git source and deploys it to an existing app, the
manual counterpart to a push-triggered auto-deploy ("apps git-source
set"). Asynchronous: returns a deploy attempt id immediately, the build
itself runs in the background. Poll it with "apps deploys list" or
follow its build log with "apps deploys logs <name> <id>". "trigger --wait"
blocks until the deploy finishes.

Run "%[1]s apps builds <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsBuildsTrigger(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps builds trigger", "print the deploy attempt id as JSON to stdout and nothing else", stderr)
	var repo, ref, imageRepo, buildType, dockerfile, baseDirectory, image string
	buildArgs := map[string]string{}
	fs.StringVar(&repo, "repo", "", "git repository URL to build from (required)")
	fs.StringVar(&ref, "ref", "", "git ref (branch, tag, or commit) to build from (required)")
	fs.StringVar(&imageRepo, "image-repo", "", "image name without a tag, e.g. registry.example.com/org/app")
	fs.StringVar(&buildType, "build-type", "", "dockerfile, railpack, static, or image (default: the app's saved build type)")
	fs.StringVar(&dockerfile, "dockerfile", "", "Dockerfile path relative to the repo root (--build-type dockerfile), or the built output directory (--build-type static)")
	fs.StringVar(&baseDirectory, "base-directory", "", "subdirectory of the repo to build from, for a monorepo")
	fs.StringVar(&image, "image", "", "prebuilt registry reference to deploy as-is (--build-type image only, no repo/ref build)")
	fs.Var(stringMapFlag(buildArgs), "build-arg", "Dockerfile build arg as KEY=VALUE, repeatable (--build-type dockerfile only)")
	var wait bool
	var waitTimeoutStr string
	fs.BoolVar(&wait, "wait", false, "block until the deploy finishes; same exit codes as \"apps deploys wait\"")
	fs.StringVar(&waitTimeoutStr, "timeout", "10m", "with --wait, give up after this long")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps builds trigger <name> --repo URL --ref REF [flags]\n\nBuilds an image from a git source and deploys it to <name>.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps builds trigger", "app name")
	if !ok {
		return exitUsage
	}
	if repo == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps builds trigger requires --repo\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	if ref == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps builds trigger requires --ref\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	var waitTimeout time.Duration
	if wait {
		d, derr := parseOpTimeout(waitTimeoutStr)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waitTimeout = d
	}

	req := buildTriggerRequest{
		RepoURL:   repo,
		Ref:       ref,
		ImageRepo: imageRepo,
		Build: buildTriggerRequestBuild{
			Type:          buildType,
			Path:          dockerfile,
			BaseDirectory: baseDirectory,
			Image:         image,
		},
	}
	if len(buildArgs) > 0 {
		req.Build.Args = buildArgs
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	// Without an explicit build type the server defaults to dockerfile, so use the app's saved settings.
	if buildType == "" {
		// Saved settings describe the saved repo only, and an image app has no repo build.
		if gs, gerr := client.GetGitSource(ctx, name); gerr == nil && gs.BuildType != "" && gs.BuildType != "image" && sameRepo(gs.RepoURL, repo) {
			req.Build.Type = gs.BuildType
			if dockerfile == "" {
				req.Build.Path = gs.BuildPath
			}
			if baseDirectory == "" {
				req.Build.BaseDirectory = gs.BaseDirectory
			}
		}
	}

	if det, detErr := client.DetectFramework(ctx, repo, ref); detErr == nil && det.Detected {
		req.DetectedFramework = det.FrameworkName
	}

	result, err := client.TriggerBuild(ctx, name, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("trigger build for app %q: %w", name, err))
	}

	if result.WaitingForNode != nil {
		return reportNodeWait(prog, name, result.ID, *result.WaitingForNode, wait, stdout, stderr, of, result)
	}
	var waiter *deployWaiter
	if wait {
		waiter = &deployWaiter{prog: prog, client: client, name: name, timeout: waitTimeout, stdout: stdout, stderr: stderr, jsonOut: jsonOut, of: of, lookupEnv: lookupEnv}
	}
	return accepted(waiter, stdout, stderr, of, result, result.ID, func() {
		_, _ = fmt.Fprintf(stdout, "build triggered for app %q, deploy attempt %q (check \"apps deploys list %s\" or \"apps deploys logs %s %s\")\n", name, result.ID, name, name, result.ID)
	})
}

// sameRepo compares repository URLs, ignoring case, a trailing slash and a .git suffix.
func sameRepo(a, b string) bool {
	norm := func(u string) string {
		u = strings.ToLower(strings.TrimSpace(u))
		u = strings.TrimSuffix(u, "/")
		return strings.TrimSuffix(u, ".git")
	}
	return a != "" && norm(a) == norm(b)
}
