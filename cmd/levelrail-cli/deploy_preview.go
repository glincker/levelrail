package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/spec"
)

const (
	previewPollInterval = 2 * time.Second
	// previewPollErrors is how many status reads in a row may fail before the wait gives up.
	previewPollErrors = 5
)

var previewNameInvalid = regexp.MustCompile(`[^A-Za-z0-9._/-]+`)

// previewFlag is --preview or --preview=NAME.
type previewFlag struct {
	on   bool
	name string
}

func (p *previewFlag) String() string { return p.name }

func (p *previewFlag) IsBoolFlag() bool { return true }

func (p *previewFlag) Set(v string) error {
	switch v {
	case "true":
		p.on, p.name = true, ""
	case "false":
		p.on, p.name = false, ""
	case "":
		return fmt.Errorf("a preview name cannot be empty")
	default:
		if previewNameInvalid.MatchString(v) {
			return fmt.Errorf("a preview name takes letters, digits, dots, dashes, underscores and slashes")
		}
		p.on, p.name = true, v
	}
	return nil
}

// checkPreviewFlags refuses flags that change the app itself, which a preview never does.
func checkPreviewFlags(fs *flag.FlagSet) error {
	var bad []string
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "env", "secret", "env-file", "build-env", "upload-hash", "static", "wait-url", "watch", "watch-timeout", "port":
			bad = append(bad, "--"+f.Name)
		}
	})
	if len(bad) > 0 {
		return newValidationError("--preview cannot be combined with %s: a preview uses the app's own settings", strings.Join(bad, ", "))
	}
	return nil
}

// defaultPreviewName is the user name plus the git branch, so two people on one branch keep separate previews.
func defaultPreviewName(dir string, lookupEnv func(string) (string, bool)) string {
	var parts []string
	for _, key := range []string{"USER", "USERNAME"} {
		if v, ok := lookupEnv(key); ok && v != "" {
			parts = append(parts, v)
			break
		}
	}
	if ref := detectGitAt(dir).Ref; ref != "" {
		parts = append(parts, ref)
	} else {
		parts = append(parts, dirAppName(dir))
	}
	name := strings.Trim(previewNameInvalid.ReplaceAllString(strings.Join(parts, "/"), "-"), "-/")
	if name == "" {
		return "preview"
	}
	return name
}

type previewDeployResult struct {
	App       string `json:"app"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Hash      string `json:"hash"`
	Status    string `json:"status"`
	URL       string `json:"url,omitempty"`
	Note      string `json:"note,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

// runPreviewDeploy uploads plan and runs it as a preview of an app that already exists.
func runPreviewDeploy(ctx context.Context, client *Client, prog string, inf upInference, plan sourceupload.Plan, name string, maxBytes int64, timeout time.Duration, up *deployUploadResult, stdout, stderr io.Writer, of outputFlags, jsonOut bool) int {
	app := inf.Flags.name
	if _, exists, err := lookupApp(ctx, client, app); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("look up app %q: %w", app, err))
	} else if !exists {
		return reportError(stdout, stderr, jsonOut, newValidationError("app %q does not exist yet: a preview is a copy of a running app. Name another app with --app, or create this one with \"%s deploy\"", app, prog))
	}
	hash, err := packAndUpload(ctx, client, app, plan, maxBytes, up, stderr, jsonOut)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	req := apiclient.LocalPreviewRequest{Name: name, UploadHash: hash, Build: apiclient.LocalPreviewBuild{Type: inf.Flags.buildType}}
	if inf.Flags.buildType == spec.BuildDockerfile {
		req.Build.Path = inf.Flags.dockerfile
	}
	started, err := client.CreateLocalPreview(ctx, app, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview %q of app %q: %w", name, app, err))
	}
	if !jsonOut {
		_, _ = fmt.Fprintf(stderr, "building preview %q of app %q\n", name, app)
	}
	row, done, err := waitForPreview(ctx, client, app, started, timeout)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("the preview keeps deploying on the server, check it with \"%s apps branch-deploys list %s\": %w", prog, app, err))
	}
	res := previewDeployResult{App: app, Name: name, Slug: row.Slug, Hash: hash, Status: row.Status, URL: row.URL, Note: row.StatusReason, ExpiresAt: row.ExpiresAt}
	if !done {
		res.Status = "timeout"
	}
	code := writeScheduledTaskResult(stdout, stderr, of, res, func() { printPreviewResult(stdout, stderr, prog, res) })
	switch {
	case code != exitOK:
		return code
	case !done:
		return exitDeployTimeout
	case row.Status != "active":
		return exitDeployNotHealthy
	default:
		return exitOK
	}
}

func printPreviewResult(stdout, stderr io.Writer, prog string, res previewDeployResult) {
	switch res.Status {
	case "active":
		if res.URL != "" {
			_, _ = fmt.Fprintln(stdout, res.URL)
		}
		_, _ = fmt.Fprintf(stderr, "preview %q is ready\n", res.Name)
		if res.URL == "" {
			_, _ = fmt.Fprintln(stderr, "it has no URL: set an apps base domain or a primary domain on the server")
		}
		if res.Note != "" {
			_, _ = fmt.Fprintln(stderr, "note: "+res.Note)
		}
		if res.ExpiresAt != "" {
			_, _ = fmt.Fprintf(stderr, "it is removed at %s unless you send it again\n", res.ExpiresAt)
		}
	case "timeout":
		_, _ = fmt.Fprintf(stderr, "still deploying on the server, check it with: %s apps branch-deploys list %s\n", prog, res.App)
	default:
		_, _ = fmt.Fprintf(stderr, "preview %q %s: %s\nthe app itself was not touched\n", res.Name, res.Status, res.Note)
	}
	_, _ = fmt.Fprintf(stderr, "remove it with: %s apps branch-deploys delete %s %s\n", prog, res.App, res.Slug)
}

// waitForPreview polls until the preview is no longer deploying. done is false when timeout ran out first.
func waitForPreview(ctx context.Context, client *Client, app string, row apiclient.BranchDeploy, timeout time.Duration) (last apiclient.BranchDeploy, done bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	failures := 0
	for {
		list, lerr := client.ListBranchDeploys(ctx, app)
		if ctx.Err() != nil {
			return row, false, nil
		}
		if lerr != nil {
			if failures++; failures >= previewPollErrors {
				return row, false, lerr
			}
		} else {
			failures = 0
			cur, found := findPreview(list.Deploys, row.Slug)
			if !found {
				return row, false, fmt.Errorf("preview %q was removed while it deployed", row.Branch)
			}
			if row = cur; row.Status != "deploying" {
				return row, true, nil
			}
		}
		select {
		case <-ctx.Done():
			return row, false, nil
		case <-time.After(previewPollInterval):
		}
	}
}

func findPreview(rows []apiclient.BranchDeploy, slug string) (apiclient.BranchDeploy, bool) {
	for _, d := range rows {
		if d.Slug == slug {
			return d, true
		}
	}
	return apiclient.BranchDeploy{}, false
}
