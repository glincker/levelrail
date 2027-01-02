package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/platformimport"
)

type migrateCoolifyFlags struct {
	coolifyURL          string
	coolifyToken        string
	outDir              string
	apply               bool
	includeSecretValues bool
	jsonOut             bool
	dryRun, verify      bool
	insecureTLS         bool
	allowPrivate        bool
	only                string
	stageDir            string
	domainSuffix        string
	nodeMap             string
	createWebhooks      bool
	importBackups       bool
	enableBackups       bool
	s3Storages          string
}

// runMigrateCoolify implements "migrate coolify": writes app.yaml files and a report, or creates apps on a target with --apply.
// Coolify's token uses --token; the target uses --target-token and --target-api-url, since this command talks to two APIs.
func runMigrateCoolify(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	resume := false
	if len(args) > 0 {
		switch args[0] {
		case "resume":
			resume, args = true, args[1:]
		case "undo":
			return runMigrateUndo(prog, "coolify", args[1:], os.Stdin, stdout, stderr, lookupEnv)
		}
	}
	fs := flag.NewFlagSet(prog+" migrate coolify", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var f migrateCoolifyFlags
	var targetTokenFlag, targetAPIURLFlag, targetProfileFlag, journalFlag string
	fs.StringVar(&f.coolifyURL, "url", "", "Coolify instance base URL, e.g. https://coolify.example.com (required)")
	fs.StringVar(&f.coolifyToken, "token", "", "Coolify API bearer token (required)")
	fs.StringVar(&f.outDir, "out-dir", "./migrated", "directory to write generated app.yaml files and secrets into (file mode only, i.e. when --apply is not given)")
	fs.BoolVar(&f.apply, "apply", false, "create apps directly on the target Levelrail instance (POST /api/v1/apps) instead of writing files")
	fs.BoolVar(&f.includeSecretValues, "include-secret-values", false, "fetch real env var values from Coolify (requires a Coolify token with the read:sensitive ability); never written into a generated app.yaml, only into a companion secrets file or applied via PUT .../secrets/{key}")
	fs.StringVar(&targetTokenFlag, "target-token", "", "Levelrail API token, --apply only (overrides "+apiTokenEnvHelp+" and the credentials file)")
	fs.StringVar(&targetAPIURLFlag, "target-api-url", "", "Levelrail control plane base URL, --apply only (overrides "+apiURLEnvHelp+" and the credentials file, default "+defaultAPIURL+")")
	fs.StringVar(&targetProfileFlag, "target-profile", "", "named credentials profile to read the target Levelrail instance from, --apply only (overrides "+envProfile+", default \""+defaultProfile+"\")")
	fs.BoolVar(&f.dryRun, "dry-run", false, "read Coolify and print the exact plan, per-resource outcomes and the cutover checklist; creates and writes nothing")
	fs.BoolVar(&f.verify, "verify", false, "like --dry-run, but asked of the target control plane so apps already imported show as imported")
	fs.StringVar(&f.only, "only", "", "comma-separated app names or Coolify ids, --dry-run and --verify only")
	fs.BoolVar(&f.insecureTLS, "insecure-tls", false, "skip TLS verification of Coolify, --dry-run and --verify only")
	fs.BoolVar(&f.allowPrivate, "allow-private", false, "allow a private-network Coolify address (--verify also needs APP_IMPORT_ALLOW_PRIVATE_NETWORKS=true on the control plane)")
	fs.StringVar(&f.stageDir, "stage-dir", defaultStageDir, "directory to stage one-click services into as compose.yaml files; staging writes files only, nothing is deployed")
	fs.StringVar(&f.domainSuffix, "domain-suffix", "", "parent domain for the hosts of staged services (default localhost, so nothing routes publicly)")
	fs.BoolVar(&f.jsonOut, "json", false, "print the migration report as JSON to stdout and nothing else")
	fs.StringVar(&f.nodeMap, "node-map", "", "comma-separated source-server=node pairs; --apply puts each app on the named node, unknown nodes are refused before anything is created")
	fs.BoolVar(&f.createWebhooks, "create-webhooks", false, createWebhooksHelp)
	fs.BoolVar(&f.importBackups, "import-backups", false, "also import database backup schedules and S3 destinations (created with --apply)")
	fs.BoolVar(&f.enableBackups, "enable-backup-schedules", false, "keep imported schedules running when they were on in Coolify (default: imported paused)")
	fs.StringVar(&f.s3Storages, "s3-storages", "", "JSON file of Coolify S3 storage UUID to endpoint, region, bucket and keys")
	fs.StringVar(&journalFlag, "journal", "", journalFlagHelp)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, migrateCoolifyUsage(prog)) }

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}

	if resume {
		f.apply = true
	}
	if journalFlag != "" && !f.apply {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("%s", "--journal records an --apply run: add --apply, or use resume or undo"))
	}
	if f.coolifyURL == "" || f.coolifyToken == "" {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("--url and --token (Coolify's own) are both required"))
	}

	if !f.importBackups && (f.enableBackups || f.s3Storages != "") {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("--enable-backup-schedules and --s3-storages need --import-backups"))
	}
	if f.importBackups && (f.dryRun || f.verify) {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("--import-backups is not part of --dry-run or --verify: run without --apply to see the plan"))
	}
	storages, err := readCoolifyS3Storages(f.s3Storages)
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("%s", err.Error()))
	}

	ctx := context.Background()
	if f.dryRun || f.verify {
		if f.apply {
			return reportError(stdout, stderr, f.jsonOut, newValidationError("--dry-run and --verify create nothing: drop --apply"))
		}
		return runCoolifyExit(ctx, prog, coolifyExitFlags{url: f.coolifyURL, token: f.coolifyToken, verify: f.verify, insecureTLS: f.insecureTLS,
			allowPrivate: f.allowPrivate, allowLoopback: envIsTrue(lookupEnv, platformimport.AllowLoopbackEnv), jsonOut: f.jsonOut, only: f.only,
			createWebhooks: f.createWebhooks, lookupEnv: lookupEnv},
			func() *Client {
				return apiClientFromFlags(prog, targetAPIURLFlag, targetTokenFlag, targetProfileFlag, lookupEnv)
			}, stdout, stderr)
	}
	coolify := NewCoolifyClient(f.coolifyURL, f.coolifyToken)

	apps, err := coolify.ListApplications(ctx)
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("list coolify applications: %w", err))
	}

	report := migrationReport{CoolifyURL: f.coolifyURL, Applied: f.apply}
	for _, summary := range apps {
		report.Apps = append(report.Apps, fetchAndMapApplication(ctx, coolify, summary, f.includeSecretValues))
	}

	services, disc, err := discoverCoolifyServices(ctx, f, lookupEnv)
	switch {
	case err != nil && f.importBackups:
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("read coolify databases for --import-backups: %w", err))
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "warning: could not read Coolify services, they are not included: %v\n", err)
	}
	report.Apps = append(report.Apps, services...)
	if f.importBackups {
		report.Backups = planCoolifyBackups(ctx, coolify, disc.Databases, storages, backupPlanOptionsFromEnv(ctx, f.enableBackups, lookupEnv), stderr)
		report.Backups.FinishPlan(len(storages) > 0)
		if report.Backups != nil && f.apply {
			report.Backups.Creds = coolifyS3Credentials(storages)
		}
	}

	return runMigrationPipeline(ctx, &report, migratePipelineFlags{
		apply: f.apply, outDir: f.outDir, stageDir: f.stageDir, jsonOut: f.jsonOut,
		targetToken: targetTokenFlag, targetAPIURL: targetAPIURLFlag, targetProfile: targetProfileFlag, nodeMap: f.nodeMap,
		createWebhooks: f.createWebhooks,
		source:         "coolify", sourceURL: f.coolifyURL, journalPath: journalFlag, resume: resume,
	}, prog, stdout, stderr, lookupEnv)
}

// discoverCoolifyServices maps the one-click services Coolify runs, and returns the discovery
// for the backup import. The caller decides whether a read failure stops the run.
func discoverCoolifyServices(ctx context.Context, f migrateCoolifyFlags, lookupEnv func(string) (string, bool)) ([]mappedApp, *platformimport.Discovery, error) {
	src, err := platformimport.NewCoolify(f.coolifyURL, f.coolifyToken, platformimport.ClientOptions{
		Policy: platformimport.NetworkPolicy{AllowPrivate: f.allowPrivate, AllowLoopback: envIsTrue(lookupEnv, platformimport.AllowLoopbackEnv)}, Insecure: f.insecureTLS})
	if err != nil {
		return nil, nil, err
	}
	disc, err := src.Discover(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := make([]mappedApp, 0, len(disc.Services))
	for _, svc := range disc.Services {
		out = append(out, mapCoolifyService(svc, f.domainSuffix))
	}
	return out, disc, nil
}

// fetchAndMapApplication maps one Coolify application. A fetch failure is a blocking issue for that app only, not the whole command.
func fetchAndMapApplication(ctx context.Context, coolify *CoolifyClient, summary coolifyApplication, includeSecretValues bool) mappedApp {
	full, err := coolify.GetApplication(ctx, summary.UUID)
	if err != nil {
		return blockingFetchIssue(summary.Name, fmt.Sprintf("could not fetch full application detail: %v", err))
	}
	envs, err := coolify.ListEnvs(ctx, summary.UUID)
	if err != nil {
		return blockingFetchIssue(summary.Name, fmt.Sprintf("could not fetch environment variables: %v", err))
	}
	out := mapCoolifyApplication(full, envs, includeSecretValues)
	if out.Blocking || out.Compose != nil {
		return out
	}
	st, err := coolify.ListStorages(ctx, summary.UUID)
	if err != nil {
		out.Issues = appendIssue(out.Issues, "volumes", issueReview, "could not read this app's storages, so no volume or config file was imported: check Persistent Storage in Coolify and recreate them before deploying")
		return out
	}
	vols := make([]sourceVolume, 0, len(st.Persistent))
	for _, p := range st.Persistent {
		vols = append(vols, sourceVolume{Name: p.Name, HostPath: p.HostPath, ContainerPath: p.MountPath})
	}
	out.Service.Volumes, out.Issues = mapSourceVolumes(vols, out.Service.BuildType, out.Issues)
	out.Files, out.Issues = mapFileStorages(st, includeSecretValues, out.Issues)
	return out
}

func migrateCoolifyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s migrate coolify --url URL --token TOKEN [flags]
  %[1]s migrate coolify resume --journal FILE --url URL --token TOKEN [flags]
  %[1]s migrate coolify undo --journal FILE [--dry-run] [--yes] [--force] [--include-data]

Recommended: "%[1]s import apps --from coolify" stages and verifies apps and can roll
them back. This command stays for writing app.yaml files and direct creation.

One-way migration from a live Coolify instance to Levelrail. Default
mode writes app.yaml files plus a migration report; --apply creates apps
directly on a target Levelrail instance instead of writing files.

Flags:
  --url string                     Coolify instance base URL, e.g. https://coolify.example.com (required)
  --token string                   Coolify API bearer token (required)
  --stage-dir string              directory for staged one-click services, default ./migrated/compose (written in both modes, never deployed)
  --domain-suffix string      parent domain for staged service hosts, default localhost
  --out-dir string                directory for generated files, default ./migrated (file mode only)
  --apply                            create apps on the target Levelrail instance instead of writing files
  --dry-run                       print the exact plan, per-resource outcomes and cutover checklist; writes nothing
  --verify                         the same report from the target, so apps already imported show as imported
  --only string                   limit --dry-run and --verify to these app names or Coolify ids
  --insecure-tls                  skip TLS verification of Coolify (--dry-run and --verify, and the services read)
  --allow-private                 allow a private-network Coolify address
  --import-backups                also import database backup schedules and S3 destinations
  --s3-storages string            with --import-backups, JSON file keyed by Coolify storage UUID: {"name","endpoint",
                                  "region","bucket","access_key_id","secret_access_key"}; without an entry the
                                  destination is listed with the command to create it
  --enable-backup-schedules       keep imported schedules running when they were on (default: imported paused)
  --include-secret-values     fetch real env var values from Coolify (requires a Coolify token with the read:sensitive ability)
  --target-token string        Levelrail API token, --apply only (default: %[2]s env var, then the credentials file)
  --target-profile string      named credentials profile for the target Levelrail instance, --apply only
  --target-api-url string    Levelrail control plane base URL, --apply only (default: %[3]s env var, then %[4]s)
  --json                             print the migration report as JSON to stdout, nothing else
  --node-map string               source-server=node pairs, comma-separated; --apply places each app on its node,
                                  an unmapped server stays on the control plane node, an unknown node is refused
  --create-webhooks                with --apply, register one push webhook per git-sourced app through the
                                  connected git provider for its host (default off, it writes to the git host);
                                  without --apply the report lists what would be created
  --journal string                with --apply, the apply journal to write (default under the config dir,
                                  printed at the end); resume reads it and continues the open steps
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help

One-click services are staged as <stage-dir>/<name>/compose.yaml with generated
secrets and the printed "compose deploy" command; unsupported keys are listed.

--dry-run and --verify cover what this command's file and --apply modes do
not: databases, volumes, scheduled tasks, webhooks, servers and a DNS
switch order. Stage them with "import apps --from coolify".

Every --apply run writes a journal of what it created, step by step (names
and step states only, never values or secrets). "resume" re-reads the
source with the same flags and finishes the open steps without re-creating
anything; apps that already existed are left alone. "undo" removes only
what the run created; see "%[1]s migrate coolify undo -h".

Git repo/branch identity is not persisted Levelrail state today: the
report prints the exact "apps create --repo ... --ref ..." follow-up
command for each migrated app that had one.
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
