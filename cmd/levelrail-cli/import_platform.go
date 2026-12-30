package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/platformimport"
)

const envImportSourceToken = "APP_IMPORT_SOURCE_TOKEN" //nolint:gosec // env var name, not a credential

var importFilePlatforms = []string{"ecs", "easypanel", "nomad"}

var importLivePlatforms = []string{"coolify", "dokploy", "caprover", "heroku", "vercel", "render", "portainer", "digitalocean", "netlify", "fly", "railway"}

// importDefaultURLs are the public APIs of the hosted platforms.
var importDefaultURLs = map[string]string{
	"heroku": platformimport.DefaultHerokuURL, "vercel": platformimport.DefaultVercelURL,
	"render": platformimport.DefaultRenderURL, "digitalocean": platformimport.DefaultDOAppsURL,
	"railway": platformimport.DefaultRailwayURL,
	"fly":     platformimport.DefaultFlyURL,
	"netlify": platformimport.DefaultNetlifyURL,
}

type importPlatformFlags struct {
	url, token, only, collision, apiURL, profile, dbVersion, team string
	cloudAccount, file, backupTarget                              string
	tokenStdin, dryRun, jsonOut                                   bool
	insecure, allowPrivate, allowLoopback                         bool
}

func runImportPlatform(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, importPlatformUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	platform := args[0]
	if platform == "undo" {
		return runImportPlatformUndo(prog, args[1:], stdin, stdout, stderr, lookupEnv)
	}
	_, isFile := platformimport.NewFileSource(platformimport.Platform(platform), nil)
	if !isFile && !slices.Contains(importLivePlatforms, platform) {
		return usageError(stderr, prog, fmt.Sprintf("unknown platform %q, want %s (for a fly.toml or netlify.toml use: %s import fly|netlify FILE)", platform, strings.Join(append(slices.Clone(importLivePlatforms), importFilePlatforms...), ", "), prog))
	}
	var f importPlatformFlags
	fs := flag.NewFlagSet(prog+" import platform", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importPlatformUsage(prog)) }
	fs.StringVar(&f.url, "url", "", "source platform base URL")
	fs.StringVar(&f.backupTarget, "backup-target", "", "existing backup target id: schedules of the databases this run creates go there, paused")
	fs.StringVar(&f.token, "token", "", "source platform token (prefer "+envImportSourceToken+" or --token-stdin)")
	fs.BoolVar(&f.tokenStdin, "token-stdin", false, "read the source token from the first line of stdin")
	fs.BoolVar(&f.dryRun, "dry-run", false, "report what would be created without creating anything")
	fs.StringVar(&f.only, "only", "", "comma-separated source ids or names to import")
	fs.StringVar(&f.collision, "collision", "suffix", "name collision handling: suffix or skip")
	fs.StringVar(&f.dbVersion, "db-version", "", "engine version for source databases that report none, e.g. postgres=16,redis=7.4")
	fs.StringVar(&f.team, "team", "", "Vercel team id (team_...) or slug, default is the personal account")
	fs.BoolVar(&f.insecure, "insecure-tls", false, "skip TLS verification of the source")
	fs.BoolVar(&f.allowPrivate, "allow-private", false, "allow a private-network source (also needs the control plane env opt-in)")
	fs.BoolVar(&f.allowLoopback, "allow-loopback", false, "allow a loopback source (also needs the control plane env opt-in)")
	fs.StringVar(&f.apiURL, "api-url", "", "control plane API base URL")
	fs.StringVar(&f.profile, "profile", "", "named credentials profile for the control plane")
	fs.BoolVar(&f.jsonOut, "json", false, "print the report as JSON")
	fs.StringVar(&f.cloudAccount, "cloud-account", "", "digitalocean: use a connected cloud account id instead of a token")
	fs.StringVar(&f.file, "file", "", "export file for ecs")
	var em importEmitFlags
	bindImportEmitFlags(fs, &em, true)
	if err := fs.Parse(args[1:]); err != nil {
		return exitUsage
	}
	if f.cloudAccount != "" && (platform != "digitalocean" || f.url != "" || f.token != "" || f.tokenStdin || em.active()) {
		return usageError(stderr, prog, "--cloud-account is digitalocean only and replaces --url, --token and --emit")
	}
	var snapshot []byte
	if isFile {
		if f.file == "" {
			return usageError(stderr, prog, fmt.Sprintf("--file is required for %s", platform))
		}
		data, err := readBoundedFile(f.file, int64(envInt(lookupEnv, envStackFileMaxBytes, defaultComposeBytes)))
		if err != nil {
			return reportError(stdout, stderr, f.jsonOut, err)
		}
		snapshot = data
	}
	if f.url == "" && f.cloudAccount == "" {
		f.url = importDefaultURLs[platform]
	}
	if f.url == "" && f.cloudAccount == "" && !isFile {
		return usageError(stderr, prog, "--url is required")
	}
	token := ""
	if f.cloudAccount == "" && !isFile {
		t, code, ok := resolveSourceToken(prog, f, stdin, stderr, lookupEnv)
		if !ok {
			return code
		}
		token = t
	}
	if em.active() {
		return runImportPlatformEmit(prog, platform, f, em, token, snapshot, stdout, stderr)
	}
	req := apiclient.PlatformImportRequest{Platform: platform, URL: f.url, Token: token, InsecureTLS: f.insecure,
		AllowPrivate: f.allowPrivate, AllowLoopback: f.allowLoopback, Collision: f.collision, CloudAccountID: f.cloudAccount, Snapshot: string(snapshot), BackupScheduleTargetID: f.backupTarget}
	dbv, err := platformimport.ParseDBVersions(f.dbVersion)
	if err != nil {
		return usageError(stderr, prog, fmt.Sprintf("--db-version: %v", err))
	}
	req.DBVersions = dbv
	if f.team != "" {
		if req.TeamID, err = importTeam(platform, f.team); err != nil {
			return usageError(stderr, prog, fmt.Sprintf("--team: %v", err))
		}
	}
	for _, o := range strings.Split(f.only, ",") {
		if o = strings.TrimSpace(o); o != "" {
			req.Only = append(req.Only, o)
		}
	}
	client := apiClientFromFlags(prog, f.apiURL, "", f.profile, lookupEnv)
	ctx := context.Background()
	var rep apiclient.PlatformImportReport
	if f.dryRun {
		rep, err = client.DiscoverPlatformImport(ctx, req)
	} else {
		rep, err = client.ApplyPlatformImport(ctx, req)
	}
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("import from %s: %w", platform, err))
	}
	if f.jsonOut {
		if err := writeJSONValue(stdout, rep); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitNetwork
		}
	} else {
		printPlatformImportReport(stdout, rep, f.dryRun)
	}
	if !f.dryRun {
		saveImportUndo(prog, client.BaseURL(), rep.Journal, stderr)
	}
	if rep.Counts["failed"] > 0 {
		return exitCheckFailed
	}
	return exitOK
}

// runImportPlatformEmit reads the source here (read-only) and writes stack documents instead of creating anything.
func runImportPlatformEmit(prog, platform string, f importPlatformFlags, em importEmitFlags, token string, snapshot []byte, stdout, stderr io.Writer) int {
	opts, err := em.options(platform + "-import")
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, err)
	}
	dbv, err := platformimport.ParseDBVersions(f.dbVersion)
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("--db-version: %v", err))
	}
	team := ""
	if f.team != "" {
		if team, err = importTeam(platform, f.team); err != nil {
			return reportError(stdout, stderr, f.jsonOut, newValidationError("--team: %v", err))
		}
	}
	src, isFile := platformimport.NewFileSource(platformimport.Platform(platform), snapshot)
	if !isFile {
		src, err = platformimport.NewSource(platformimport.Platform(platform), f.url, token, platformimport.ClientOptions{
			Policy: platformimport.NetworkPolicy{AllowPrivate: f.allowPrivate, AllowLoopback: f.allowLoopback}, Insecure: f.insecure, Team: team})
		if err != nil {
			return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("import from %s: %w", platform, err))
		}
	}
	disc, err := src.Discover(context.Background())
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("import from %s: %w", platform, err))
	}
	var only []string
	for _, o := range strings.Split(f.only, ",") {
		if o = strings.TrimSpace(o); o != "" {
			only = append(only, o)
		}
	}
	plan := platformimport.BuildPlan(disc, platformimport.PlanOptions{Only: only, Collision: platformimport.CollisionSuffix, DBVersions: dbv})
	files, err := platformimport.EmitStack(plan.EmitInput(), opts)
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("%v", err))
	}
	return finishEmit(prog, opts, em.out, files, em.force, f.jsonOut, stdout, stderr)
}

// importTeam checks --team: a Vercel team, or a Fly organization slug.
func importTeam(platform, team string) (string, error) {
	switch platform {
	case "vercel":
		return platformimport.ValidateVercelTeam(team)
	case "fly":
		return strings.TrimSpace(team), nil
	}
	return "", errors.New("only for vercel and fly")
}

func resolveSourceToken(prog string, f importPlatformFlags, stdin io.Reader, stderr io.Writer, lookupEnv func(string) (string, bool)) (string, int, bool) {
	switch {
	case f.tokenStdin:
		line, err := readTyped(stdin)
		line = strings.TrimSpace(line)
		if line == "" {
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "%s: read token from stdin: %v\n", prog, err)
			} else {
				_, _ = fmt.Fprintf(stderr, "%s: the token on stdin is empty\n", prog)
			}
			return "", exitUsage, false
		}
		return line, exitOK, true
	case f.token != "":
		_, _ = fmt.Fprintf(stderr, "%s: warning: --token is visible in shell history and the process list, prefer %s or --token-stdin\n", prog, envImportSourceToken)
		return f.token, exitOK, true
	}
	if v, ok := lookupEnv(envImportSourceToken); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v), exitOK, true
	}
	_, _ = fmt.Fprintf(stderr, "%s: a source token is required: set %s, use --token-stdin, or pass --token\n", prog, envImportSourceToken)
	return "", exitUsage, false
}

func printPlatformImportReport(w io.Writer, rep apiclient.PlatformImportReport, dryRun bool) {
	mode := "Import result"
	if dryRun {
		mode = "Dry run (nothing was created)"
	}
	_, _ = fmt.Fprintf(w, "%s from %s\n\n", mode, rep.Platform)
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tSOURCE\tTARGET\tSTATUS")
	for _, it := range rep.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.Kind, it.SourceName, it.Target, it.Status)
	}
	_ = tw.Flush()
	for _, it := range rep.Items {
		if len(it.Reasons) == 0 && len(it.Manual) == 0 && it.Cutover == nil {
			continue
		}
		_, _ = fmt.Fprintf(w, "\n%s %q (%s)\n", it.Kind, it.SourceName, it.Status)
		for _, r := range it.Reasons {
			_, _ = fmt.Fprintf(w, "  - %s\n", r)
		}
		for _, m := range it.Manual {
			_, _ = fmt.Fprintf(w, "  next: %s\n", m)
		}
		printImportCutover(w, it.Cutover)
	}
	printImportSchedules(w, rep.Backups)
	for _, n := range rep.Notes {
		_, _ = fmt.Fprintf(w, "\nNote: %s\n", n)
	}
}

func printImportSchedules(w io.Writer, b *apiclient.PlatformImportBackups) {
	if b == nil || len(b.Schedules) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "\nBackup schedules:")
	for _, s := range b.Schedules {
		_, _ = fmt.Fprintf(w, "  %s %q to %q: %s, paused: %t\n", s.Database, s.Cron, s.Target, s.State, s.Paused)
		if s.Detail != "" {
			_, _ = fmt.Fprintf(w, "    - %s\n", s.Detail)
		}
	}
}

func printImportCutover(w io.Writer, c *apiclient.PlatformImportCutover) {
	if c == nil {
		return
	}
	_, _ = fmt.Fprintf(w, "  switch: downtime %s, side by side: %t\n", c.Downtime, c.SideBySide)
	for _, d := range c.DNS {
		cur := d.Current
		if cur == "" {
			cur = "unknown"
		}
		_, _ = fmt.Fprintf(w, "  dns: %s from %s to %s\n", d.Domain, cur, d.New)
	}
	for _, v := range c.DataToCopy {
		if v.SizeBytes > 0 {
			_, _ = fmt.Fprintf(w, "  copy: %s (%d bytes)\n", v.Name, v.SizeBytes)
		} else {
			_, _ = fmt.Fprintf(w, "  copy: %s\n", v.Name)
		}
	}
}

func importPlatformUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s import platform coolify|dokploy|caprover|heroku|vercel|render|portainer|digitalocean|netlify|fly|railway --url URL [flags]

To move apps from Coolify, Dokploy or CapRover, prefer "%[1]s import apps": it
stages them stopped, verifies them and can roll back. This command creates
resources directly.
  %[1]s import platform ecs --file task-definition.json [flags]
  %[1]s import platform easypanel --file export.json [flags]
  %[1]s import platform nomad --file export.json [flags]
  %[1]s import platform undo [--journal FILE] [--yes]   remove the backup targets, schedules and
                        channels the last import on this machine created; apps and databases stay

Reads apps, databases and settings from another platform (read-only) and
creates them here. Use --dry-run first. Databases and volumes are created
empty, data is not migrated. Re-running skips what was already imported.

The source token (Coolify API token, Dokploy API key, CapRover password, Heroku API token, Vercel token, Render API key) is
read from %[2]s, or --token-stdin, or --token (warns: it lands in shell
history). It is sent to this control plane in the request body only and is
never stored.

Flags:
  --url string          source platform base URL (required, Heroku, Vercel, Render, DigitalOcean, Netlify, Fly and Railway default to their public API)
  --dry-run             report only, create nothing
  --only string         comma-separated source ids or names to import
  --collision string    suffix (default) or skip when a name is taken
  --db-version string   engine version for databases the source reports none for (postgres=16,redis=7.4)
  --backup-target ID    existing backup target that takes the schedules of the databases this
                        run creates, created paused; no targets or channels are added
  --cloud-account ID    digitalocean only: read through a connected cloud account, no token
  --team string         Vercel team id or slug, or Fly organization slug (default personal)
  --insecure-tls        skip TLS verification of the source
  --allow-private       allow a private-network source (control plane also needs APP_IMPORT_ALLOW_PRIVATE_NETWORKS=true)
  --allow-loopback      allow a loopback source (control plane also needs APP_IMPORT_ALLOW_LOOPBACK=true)
  --token-stdin         read the source token from stdin
  --api-url string      control plane API base URL
  --profile string      named credentials profile for the control plane
  --json                print the report as JSON
  --emit stack          write reviewable documents instead of creating anything here
                        (reads the source only, needs no control plane); also needs --out
  --out DIR             with --emit: the directory to write into
  --stack NAME          with --emit: stack name (default PLATFORM-import)
  --project NAME        with --emit: project name (default: the stack name)
  --environment NAME    with --emit: also write an Environment and place the apps in it
  --image-repo REPO     with --emit: image path for apps with no image, as REPO/APP:latest
  --force               with --emit: overwrite files already in DIR

With --emit stack the output is a Stack, Project, Database, App and Domain
documents plus SECRETS.md (secret names only, never values) and MIGRATION.md.
Review them in a pull request, then run stack plan and stack apply.

Delete imported resources by label: apps carry import/source-id.
`, prog, envImportSourceToken)
}
