package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// previewWaitState maps preview statuses onto the waitForOperation vocabulary; states
// that need a person (held for approval, cap reached) stop the wait as failed.
func previewWaitState(status string) string {
	switch status {
	case "active":
		return "succeeded"
	case "failed", "awaiting_approval", "limit_reached", "removing":
		return "failed"
	}
	return status
}

// waitedPreview is the preview with the URL it is served at, shown once --wait saw it healthy.
type waitedPreview struct {
	previewEnvironmentResource
	URL string `json:"url,omitempty"`
}

// previewImages collects --image: one REF for an app with one service, or KEY=REF per service.
type previewImages struct {
	image    string
	services map[string]string
}

func (p *previewImages) String() string { return p.image }

func (p *previewImages) Set(v string) error {
	// An image reference never holds "=", so it always separates a service key.
	key, ref, named := strings.Cut(v, "=")
	switch {
	case !named && v == "", named && (key == "" || ref == ""):
		return fmt.Errorf("want REF, or SERVICE=REF for an app with several services")
	case named && p.image != "", !named && len(p.services) > 0:
		return fmt.Errorf("use either one plain image or SERVICE=REF for every service, not both")
	case !named && p.image != "":
		return fmt.Errorf("a second image needs a service name, use SERVICE=REF for each")
	case !named:
		p.image = v
		return nil
	}
	if _, dup := p.services[key]; dup {
		return fmt.Errorf("service %q was given two images", key)
	}
	if p.services == nil {
		p.services = map[string]string{}
	}
	p.services[key] = ref
	return nil
}

func runAppsPreviewsCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews create", "print the preview as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsCreateUsage(prog)) }
	pr := fs.Int("pr", 0, "pull request number")
	var images previewImages
	fs.Var(&images, "image", "image reference built by CI, or SERVICE=REF for each service of an app with several")
	branch := fs.String("branch", "", "head branch name, shown on the preview only")
	sha := fs.String("sha", "", "head commit SHA")
	waitP, timeoutP := opWaitFlags(fs, "preview is healthy")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps previews create", "app name")
	if !ok {
		return exitUsage
	}
	if *pr <= 0 || (images.image == "" && len(images.services) == 0) {
		_, _ = fmt.Fprintf(stderr, "%s: apps previews create requires --pr and --image\n\n", prog)
		_, _ = fmt.Fprint(stderr, appsPreviewsCreateUsage(prog))
		return exitUsage
	}

	var waitTimeout time.Duration
	if *waitP {
		d, derr := parseOpTimeout(*timeoutP)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waitTimeout = d
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	p, err := client.CreatePreviewFromImage(context.Background(), appName, apiclient.ImagePreviewRequest{PRNumber: *pr, Image: images.image, Images: images.services, Branch: *branch, SHA: *sha})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create preview for app %q pr #%d: %w", appName, *pr, err))
	}
	if *waitP {
		final, code, werr := waitForOperation(context.Background(), waitTimeout, waitPollInterval, p, func(v previewEnvironmentResource) string { return previewWaitState(v.Status) },
			func(ctx context.Context) (previewEnvironmentResource, bool, error) {
				list, lerr := client.ListPreviewEnvironments(ctx, appName)
				if lerr != nil {
					return p, false, lerr
				}
				for _, v := range list {
					if v.PRNumber == *pr {
						return v, true, nil
					}
				}
				return p, false, nil
			})
		if werr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for preview of app %q pr #%d: %w", appName, *pr, werr))
		}
		out := waitedPreview{previewEnvironmentResource: final}
		if code == exitOK && final.Domain != "" {
			out.URL = domainURLBuilder(context.Background(), client)(final.Domain)
		}
		if rc := writeScheduledTaskResult(stdout, stderr, of, out, func() {
			_, _ = fmt.Fprintf(stdout, "preview %s %s %s\n", final.PreviewAppID, waitedStatus(final.Status, code), out.URL)
		}); rc != exitOK {
			return rc
		}
		return code
	}
	return writeScheduledTaskResult(stdout, stderr, of, p, func() {
		_, _ = fmt.Fprintf(stdout, "preview %s %s %s\n", p.PreviewAppID, p.Status, p.Domain)
	})
}

func appsPreviewsCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews create <app-name> --pr N --image REF [--branch B] [--sha S] [flags]
  %[1]s apps previews create <app-name> --pr N --image web=REF --image api=REF [flags]

Deploys images your CI already built as the preview for one pull request,
with no build on the server. The app needs a connected git source with
previews enabled. An app with several services, from app.yaml or a compose
file, takes one --image SERVICE=REF for every service it builds; services that
already run a published image keep it. Needs the deploy ability.

Flags:
  --pr int                pull request number
  --image string          image reference to deploy, or SERVICE=REF, repeated for each built service
  --branch string         head branch name, shown on the preview only (not used for env overrides or the host)
  --sha string            head commit SHA
  --wait                  block until the preview is healthy, then print its URL (JSON carries url); exit 0 healthy, 5 failed or held, 6 timed out
  --timeout string        with --wait, give up and exit 6 after this long (default 5m)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                  print the preview as JSON to stdout and nothing else
  --output string         output format: json, ndjson, yaml, table, wide, text or name
  --query string          JMESPath expression to filter the result before printing
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
