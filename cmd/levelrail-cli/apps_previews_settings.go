package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsPreviewsExtend(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews extend", "print the preview as JSON to stdout and nothing else", stderr)
	hours := fs.Int("hours", 24, "hours to add to the preview's expiry")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsExtendUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	positional := fs.Args()
	if len(positional) != 2 {
		_, _ = fmt.Fprintf(stderr, "%s: apps previews extend requires an app name and a pr number\n\n", prog)
		_, _ = fmt.Fprint(stderr, appsPreviewsExtendUsage(prog))
		return exitUsage
	}
	appName := positional[0]
	prNumber, err := strconv.Atoi(positional[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("pr number must be an integer"))
	}
	if *hours < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--hours must be at least 1"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	p, err := client.ExtendPreviewEnvironment(context.Background(), appName, prNumber, *hours)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("extend preview for app %q pr #%d: %w", appName, prNumber, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, p, func() {
		_, _ = fmt.Fprintf(stdout, "preview for app %q pr #%d now expires at %s\n", appName, prNumber, p.ExpiresAt)
	})
}

func appsPreviewsExtendUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews extend <app-name> <pr-number> [--hours 24] [flags]

Pushes one preview's expiry out by the given hours, from whichever is
later: now or its current expiry. The preview is still removed when its
pull request closes.

Flags:
  --hours int             hours to add (default 24)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsPreviewsSettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews settings", "print the settings as JSON to stdout and nothing else", stderr)
	onLimit := fs.String("on-limit", "", "when the cap is full: evict_oldest, reject or queue")
	allowForks := fs.Bool("allow-forks", false, "deploy pull requests from forks without approval (they still get no environment unless --fork-secrets)")
	forkSecrets := fs.Bool("fork-secrets", false, "give fork previews the app's environment variables and secrets")
	ttlHours := fs.Int("ttl-hours", 0, "hours a preview lives without updates (0 uses the platform default)")
	maxPreviews := fs.Int("max-previews", 0, "most live previews for this app (0 uses the platform cap)")
	memory := fs.String("memory", "", "memory limit per preview, for example 256Mi (empty uses the platform default)")
	cpu := fs.Float64("cpu", 0, "cpu limit per preview (0 uses the platform default)")
	idle := fs.Int("idle-sleep-minutes", 0, "sleep a preview after this many idle minutes (0 uses the platform default)")
	dbStrategy := fs.String("database", "", "database strategy: none, shared, fresh or seed")
	seed := fs.String("seed-database", "", "database whose latest backup seeds a preview (seed strategy)")
	seedMask := fs.String("seed-mask", "", "require masked seed data: default uses the source database masking rules, empty turns it off")
	gate := fs.Bool("gate", false, "require basic auth in front of every preview (set --gate-username and --gate-password)")
	gateUser := fs.String("gate-username", "", "basic auth username for previews")
	gatePass := fs.String("gate-password", "", "basic auth password for previews (write-only)")
	indexing := fs.Bool("allow-indexing", false, "let search engines index preview URLs (hidden by default)")
	migrateCmd := fs.String("migrate-command", "", "command run once in the preview before it goes live, for example \"npm run migrate\" (empty clears it)")
	migrateTimeout := fs.Int("migrate-timeout", 0, "seconds the migrate command may run (0 uses the platform default)")
	hostTpl := fs.String("host-template", "", "preview hostname pattern with {number} or {branch}, for example pr-{number}.{domain} (empty clears it)")
	wildcard := fs.String("wildcard-domain", "", "domain the host template renders under, one of the app's own domains")
	exclude := fs.String("exclude-services", "", "comma separated services of a multi-service app that previews leave out (empty clears it)")
	requireLabel := fs.String("require-label", "", "only build a preview for pull requests carrying this label, GitHub and GitLab only (empty clears it)")
	targetBranches := fs.String("target-branches", "", "comma separated target branch globs that trigger previews, for example main,release/* (empty means the tracked branch)")
	headInclude := fs.String("head-include", "", "comma separated head branch globs a pull request must match, for example feat/*,fix/* (empty allows all)")
	headExclude := fs.String("head-exclude", "", "comma separated head branch globs that never get a preview, for example dependabot/* (empty clears it)")
	requireLabels := fs.String("require-labels", "", "comma separated labels, a pull request needs any one of them (empty clears it)")
	imageTag := fs.String("image-tag-template", "", "deploy a prebuilt image per pull request, for example ghcr.io/org/app:pr-{number} (empty clears it)")
	catchMail := fs.Bool("catch-mail", false, "give each preview its own mail inbox and point its SMTP variables there, from the next preview deploy")
	runWorkers := fs.Bool("run-workers", false, "run worker processes in previews, needs --database fresh; never for forks, shared queues are not isolated")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsSettingsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps previews settings", "app name")
	if !ok {
		return exitUsage
	}

	var req apiclient.SetPreviewPolicyRequest
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "catch-mail":
			req.CatchMail = catchMail
		case "run-workers":
			req.RunWorkers = runWorkers
		case "on-limit":
			req.OnLimit = onLimit
		case "allow-forks":
			req.AllowForkPreviews = allowForks
		case "fork-secrets":
			req.AllowForkSecrets = forkSecrets
		case "ttl-hours":
			req.TTLHours = ttlHours
		case "max-previews":
			req.MaxPreviews = maxPreviews
		case "memory":
			req.MemoryLimit = memory
		case "cpu":
			req.CPULimit = cpu
		case "idle-sleep-minutes":
			req.IdleSleepMinutes = idle
		case "database":
			req.DatabaseStrategy = dbStrategy
		case "seed-database":
			req.SeedDatabase = seed
		case "seed-mask":
			req.SeedMaskProfile = seedMask
		case "gate":
			req.GateBasicAuth = gate
		case "gate-username":
			req.GateUsername = gateUser
		case "gate-password":
			req.GatePassword = gatePass
		case "allow-indexing":
			req.AllowIndexing = indexing
		case "migrate-command":
			req.MigrateCommand = migrateCmd
		case "migrate-timeout":
			req.MigrateTimeoutSeconds = migrateTimeout
		case "image-tag-template":
			req.ImageTagTemplate = imageTag
		case "host-template":
			req.HostTemplate = hostTpl
		case "wildcard-domain":
			req.WildcardDomain = wildcard
		case "require-label":
			req.RequireLabel = requireLabel
		case "exclude-services":
			keys := splitPreviewList(*exclude)
			req.ExcludeServices = &keys
		case "target-branches":
			v := splitPreviewList(*targetBranches)
			req.TargetBranches = &v
		case "head-include":
			v := splitPreviewList(*headInclude)
			req.HeadInclude = &v
		case "head-exclude":
			v := splitPreviewList(*headExclude)
			req.HeadExclude = &v
		case "require-labels":
			v := splitPreviewList(*requireLabels)
			req.RequireLabels = &v
		}
	})

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var (
		policy apiclient.PreviewPolicyResource
		err    error
	)
	if req != (apiclient.SetPreviewPolicyRequest{}) {
		policy, err = client.SetPreviewPolicy(ctx, appName, req)
	} else {
		policy, err = client.GetPreviewPolicy(ctx, appName)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview settings for app %q: %w", appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, policy, func() {
		printPreviewSettings(stdout, appName, policy)
		printKeptGateDomains(stdout, policy.GateKeptDomains)
	})
}

func printPreviewSettings(out io.Writer, appName string, p apiclient.PreviewPolicyResource) {
	yes := map[bool]string{true: "yes", false: "no"}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "app\t%s\n", appName)
	_, _ = fmt.Fprintf(tw, "live previews (this app)\t%d of %s\n", p.LiveCount, limitLabel(p.MaxPerApp))
	_, _ = fmt.Fprintf(tw, "when the limit is full\t%s\n", p.OnLimit)
	_, _ = fmt.Fprintf(tw, "ttl\t%d hours\n", p.EffectiveTTLHours)
	_, _ = fmt.Fprintf(tw, "memory, cpu\t%s, %g\n", p.EffectiveMemory, p.EffectiveCPU)
	_, _ = fmt.Fprintf(tw, "idle sleep\t%d minutes\n", p.EffectiveIdleSleepMinutes)
	_, _ = fmt.Fprintf(tw, "database strategy\t%s\n", p.DatabaseStrategy)
	if p.SeedMaskProfile != "" {
		_, _ = fmt.Fprintf(tw, "seed mask\t%s\n", p.SeedMaskProfile)
	}
	if p.SeedUnmasked {
		_, _ = fmt.Fprintf(tw, "seed warning\tseeds real rows, add a mask profile with --seed-mask default\n")
	}
	if p.SeedDatabase != "" {
		_, _ = fmt.Fprintf(tw, "seed database\t%s\n", p.SeedDatabase)
	}
	_, _ = fmt.Fprintf(tw, "fork pull requests\t%s\n", map[bool]string{true: "deploy automatically", false: "wait for approval"}[p.AllowForkPreviews])
	_, _ = fmt.Fprintf(tw, "fork previews get secrets\t%s\n", yes[p.AllowForkSecrets])
	_, _ = fmt.Fprintf(tw, "basic auth gate\t%s\n", yes[p.GateBasicAuth])
	_, _ = fmt.Fprintf(tw, "indexed by search engines\t%s\n", yes[p.AllowIndexing])
	_, _ = fmt.Fprintf(tw, "catch mail\t%s\n", yes[p.CatchMail])
	_, _ = fmt.Fprintf(tw, "workers in previews\t%s\n", yes[p.RunWorkers])
	if p.RunWorkers {
		_, _ = fmt.Fprintf(tw, "workers warning\tshared queues and other external services are not isolated from production\n")
	}
	if p.MigrateCommand != "" {
		_, _ = fmt.Fprintf(tw, "migrate command\t%s (timeout %ds)\n", p.MigrateCommand, p.EffectiveMigrateTimeoutSeconds)
	}
	if p.HostTemplate != "" {
		_, _ = fmt.Fprintf(tw, "host template\t%s (domain %s)\n", p.HostTemplate, p.WildcardDomain)
	}
	if len(p.ExcludeServices) > 0 {
		_, _ = fmt.Fprintf(tw, "services left out\t%s\n", strings.Join(p.ExcludeServices, ", "))
	}
	if p.RequireLabel != "" {
		_, _ = fmt.Fprintf(tw, "preview label\t%s\n", p.RequireLabel)
	}
	for _, row := range []struct {
		name string
		vals []string
	}{
		{"target branches", p.TargetBranches}, {"head branches included", p.HeadInclude},
		{"head branches excluded", p.HeadExclude}, {"preview labels (any of)", p.RequireLabels},
	} {
		if len(row.vals) > 0 {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", row.name, strings.Join(row.vals, ", "))
		}
	}
	if p.ImageTagTemplate != "" {
		_, _ = fmt.Fprintf(tw, "prebuilt image\t%s\n", p.ImageTagTemplate)
	}
	_ = tw.Flush()
}

func appsPreviewsSettingsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews settings <app-name> [flags]

Shows one app's preview policy, or changes it when any policy flag is
given. Safe defaults: no production database, no secrets for forks, hidden
from search engines, smaller resources, sleep when idle.

Flags:
  --on-limit string          when the cap is full: evict_oldest (default), reject or queue
  --max-previews int         most live previews for this app (0 uses the platform cap)
  --ttl-hours int            hours a preview lives without updates (0 uses the platform default)
  --memory string            memory limit per preview, for example 256Mi
  --cpu float                cpu limit per preview
  --idle-sleep-minutes int   sleep a preview after this many idle minutes
  --database string          database strategy: none (default), shared, fresh or seed
  --seed-database string     database whose latest backup seeds a preview
  --seed-mask string         require masked seed data (default, or empty to turn off)
  --allow-forks              deploy fork pull requests without approval
  --fork-secrets             give fork previews the app's environment and secrets
  --gate                     require basic auth on previews (needs --gate-username and --gate-password)
  --gate-username string     basic auth username
  --gate-password string     basic auth password (write-only)
  --allow-indexing           let search engines index preview URLs
  --catch-mail               give each preview its own mail inbox and point SMTP variables there
  --run-workers              run worker processes in previews, needs --database fresh; never for forks, shared queues are not isolated
                             (from the next preview deploy; mail sent through a provider's HTTP API is not caught)
  --migrate-command string   command run once in the preview before it goes live (needs database strategy none)
  --migrate-timeout int      seconds the migrate command may run (0 uses the platform default)
  --host-template str        preview hostname pattern, placeholders {number} {branch} {domain}
  --wildcard-domain str      domain for {domain}; must be one of the app's own domains
  --exclude-services str     services of a multi-service app that previews leave out, comma separated
  --require-label str        only build previews for pull requests with this label (GitHub, GitLab)
  --target-branches str      target branch globs that trigger previews, comma separated (empty means the tracked branch)
  --head-include str         head branch globs a pull request must match, comma separated
  --head-exclude str         head branch globs that never get a preview, comma separated
  --require-labels str       labels where any one qualifies a pull request, comma separated (GitHub, GitLab)
  --image-tag-template str  prebuilt image per pull request, placeholders {number} {sha} {short_sha} {branch}
  --token string             API token (default: %[2]s env var, then the credentials file)
  --api-url string          control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string          named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                       print the result as JSON to stdout, nothing else
  --output string             output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string              JMESPath expression to filter the result before printing
  -h, --help                  show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// splitPreviewList trims a comma list and drops blanks; an empty string gives an empty list that clears the field.
func splitPreviewList(raw string) []string {
	out := []string{}
	for _, k := range strings.Split(raw, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}
