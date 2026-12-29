package main

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/localbuild"
)

type localDeployResult struct {
	App      string   `json:"app"`
	Platform string   `json:"platform"`
	Builder  string   `json:"builder"`
	Command  []string `json:"command"`
	Image    string   `json:"image,omitempty"`
	Deployed bool     `json:"deployed"`
	Pending  bool     `json:"pending_approval,omitempty"`

	Findings []apiclient.DockerLintFinding `json:"dockerfile_findings,omitempty"`
}

// lintLocalDockerfile checks a Dockerfile on this computer. It is advice only, so
// a missing file or a failed call never stops the deploy.
func lintLocalDockerfile(ctx context.Context, client *Client, path, contextDir string, stderr io.Writer) []apiclient.DockerLintFinding {
	src, err := os.ReadFile(path) //nolint:gosec // the operator's own Dockerfile
	if err != nil {
		return nil
	}
	_, statErr := os.Stat(filepath.Join(contextDir, ".dockerignore"))
	res, err := client.LintDockerfile(ctx, string(src), statErr == nil)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "note: could not check the Dockerfile: %v\n", err)
		return nil
	}
	return res.Findings
}

func printDockerfileFindings(w io.Writer, findings []apiclient.DockerLintFinding) {
	for _, f := range findings {
		loc := ""
		if f.Line > 0 {
			loc = fmt.Sprintf(" line %d", f.Line)
		}
		_, _ = fmt.Fprintf(w, "Dockerfile %s%s (%s): %s\n", f.Severity, loc, f.Rule, f.Message)
	}
}

func wantsLocalBuildDeploy(args []string) bool {
	// ref: bbe347205c48
	for _, a := range args {
		name := strings.TrimLeft(strings.SplitN(a, "=", 2)[0], "-")
		if name == "build-local" && strings.HasPrefix(a, "-") {
			return true
		}
	}
	return false
}

// runDeployLocalBuild implements "deploy [path] --build-local": build here for
// the server's CPU, stream the image and deploy it.
func runDeployLocalBuild(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var app, file, platform string
	var buildLocal, dryRun, yes bool
	dir := "."
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		dir, args = args[0], args[1:]
	}
	c, code, ok := parseBuildsCall(prog, "deploy --build-local", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&buildLocal, "build-local", true, "build on this computer")
		fs.StringVar(&app, "app", "", "app to deploy to (default: the directory name)")
		fs.StringVar(&file, "file", "", "Dockerfile to build (default: <path>/Dockerfile)")
		fs.StringVar(&platform, "platform", "", "override the server's platform")
		fs.BoolVar(&dryRun, "dry-run", false, "print the build command and change nothing")
		fs.BoolVar(&yes, "yes", false, "confirm a deploy to a protected environment")
	})
	if !ok {
		return code
	}
	if len(c.rest) == 1 {
		dir = c.rest[0]
	} else if len(c.rest) > 1 {
		return usageError(stderr, prog, "deploy --build-local takes at most one directory")
	}
	if app == "" {
		app = dirAppName(dir)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fail := func(err error) int {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("deploy --build-local: %w", err))
	}
	plan, err := c.client.GetBuildPlan(ctx, app)
	if err != nil {
		return fail(err)
	}
	if !plan.Supported {
		return fail(errors.New(plan.Reason))
	}
	if platform == "" {
		platform = plan.Platform
	}
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	tag := "local-build/" + app + ":" + hex.EncodeToString(suffix)
	build, err := localbuild.NewPlan(dir, file, platform, tag, exec.LookPath)
	if err != nil {
		return fail(err)
	}
	res := localDeployResult{App: app, Platform: platform, Builder: build.Builder, Command: build.Args}
	if build.Builder == "docker" {
		dockerfile := file
		if dockerfile == "" {
			dockerfile = filepath.Join(dir, "Dockerfile")
		}
		res.Findings = lintLocalDockerfile(ctx, c.client, dockerfile, dir, stderr)
		if !c.jsonO {
			printDockerfileFindings(stderr, res.Findings)
		}
	}
	if !dryRun {
		cmd := exec.CommandContext(ctx, build.Args[0], build.Args[1:]...) //nolint:gosec // fixed tools, the operator's own directory
		cmd.Stdout, cmd.Stderr = stderr, stderr
		if err := cmd.Run(); err != nil {
			return fail(fmt.Errorf("%s build: %w", build.Builder, err))
		}
		defer func() {
			_ = exec.CommandContext(context.WithoutCancel(ctx), "docker", "rmi", tag).Run() //nolint:gosec // the tag made above
		}()
		if !c.jsonO {
			_, _ = fmt.Fprintln(stderr, "uploading the image")
		}
		res.Image, err = uploadLocalImage(ctx, c.client, app, tag, stderr)
		if err != nil {
			return fail(err)
		}
		out, err := c.client.DeployApp(ctx, app, res.Image, yes)
		if err != nil {
			return fail(fmt.Errorf("image %s uploaded, deploy it with apps deploy: %w", res.Image, err))
		}
		res.Pending = out.PendingApproval != nil
		res.Deployed = !res.Pending
	}
	return writeResult(stdout, stderr, c.of, res, func() {
		switch {
		case dryRun:
			_, _ = fmt.Fprintf(stdout, "would build for %s and deploy to %s:\n  %s\n", res.Platform, res.App, strings.Join(res.Command, " "))
		case res.Pending:
			_, _ = fmt.Fprintf(stdout, "uploaded %s, the deploy of %s waits for approval\n", res.Image, res.App)
		default:
			_, _ = fmt.Fprintf(stdout, "deploying %s to %s, follow with: %s apps wait %s\n", res.Image, res.App, prog, res.App)
		}
	})
}

// uploadLocalImage pipes docker save through gzip into the server.
func uploadLocalImage(ctx context.Context, client *Client, app, tag string, stderr io.Writer) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	save := exec.CommandContext(ctx, "docker", "save", tag) //nolint:gosec // the tag made by the caller
	save.Stderr = stderr
	tarOut, err := save.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("docker save: %w", err)
	}
	if err := save.Start(); err != nil {
		return "", fmt.Errorf("docker save: %w", err)
	}
	pr, pw := io.Pipe()
	saved := make(chan error, 1)
	go func() {
		gz := gzip.NewWriter(pw)
		_, err := io.Copy(gz, tarOut)
		if err == nil {
			err = gz.Close()
		}
		if werr := save.Wait(); err == nil && werr != nil {
			err = fmt.Errorf("docker save: %w", werr)
		}
		_ = pw.CloseWithError(err)
		saved <- err
	}()
	image, err := client.LoadLocalImage(ctx, app, pr)
	_ = pr.Close()
	if err != nil {
		cancel()
		<-saved //nolint:errcheck // err already carries a failed save through the pipe
		return "", err
	}
	return image, <-saved
}
