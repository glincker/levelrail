package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
)

// Redeclared rather than imported, so this binary depends only on the wire contract the API accepts.
const (
	engineParamPostgres    = "postgres"
	engineParamRedis       = "redis"
	engineParamMySQL       = "mysql"
	engineParamMongoDB     = "mongodb"
	engineParamDocumentDB  = "documentdb"
	engineParamMariaDB     = "mariadb"
	engineParamKeyDB       = "keydb"
	engineParamDragonfly   = "dragonfly"
	engineParamClickHouse  = "clickhouse"
	engineParamValkey      = "valkey"
	engineParamMeilisearch = "meilisearch"
	engineParamQdrant      = "qdrant"
	engineParamTypesense   = "typesense"
	engineParamMemcached   = "memcached"
	engineParamNATS        = "nats"
	engineParamRabbitMQ    = "rabbitmq"
)

// pinnedVersionExample is the tag shape engines that refuse a floating
// "latest" expect; the server enforces the same rule.
var pinnedVersionExample = map[string]string{
	engineParamMeilisearch: "v1.55",
	engineParamQdrant:      "v1.19",
	engineParamTypesense:   "30.2",
	engineParamMemcached:   "1.6",
	engineParamNATS:        "2.15-alpine",
	engineParamRabbitMQ:    "4.1-alpine",
	engineParamDocumentDB:  "pg17-1.2.0",
}

// supportedEngineParams is every engineParam* above, in the order they
// should be listed in an error or usage message.
var supportedEngineParams = []string{
	engineParamPostgres, engineParamRedis, engineParamMySQL, engineParamMongoDB,
	engineParamDocumentDB, engineParamMariaDB, engineParamKeyDB, engineParamDragonfly, engineParamClickHouse,
	engineParamValkey, engineParamMeilisearch, engineParamQdrant, engineParamTypesense,
	engineParamMemcached, engineParamNATS, engineParamRabbitMQ,
}

// Pure validation over plain data, so it is testable without a flag.FlagSet.
type createDatabaseFlags struct {
	name    string
	engine  string
	version string
	// An explicit --node-id overrides placement; omitting it triggers auto-placement.
	nodeID    string
	nodeIDSet bool
	// existingVolume is "", "reuse" or "discard": what to do with the data
	// volume a deleted database of the same name left behind.
	existingVolume string
	// tls (required, optional, off) and auth (auto, none) apply to redis, valkey and keydb.
	tls  string
	auth string
}

// Mirrors the API's validateDatabaseResource so a bad --engine fails before any round trip.
func planDatabaseCreate(f createDatabaseFlags) (databaseResource, error) {
	var missing []string
	if f.name == "" {
		missing = append(missing, "--name")
	}
	if f.engine == "" {
		missing = append(missing, "--engine")
	}
	if len(missing) > 0 {
		return databaseResource{}, newValidationError("missing required flag(s): %s", strings.Join(missing, ", "))
	}
	if !slices.Contains(supportedEngineParams, f.engine) {
		return databaseResource{}, newValidationError("--engine must be one of %s", strings.Join(supportedEngineParams, ", "))
	}
	if err := spec.CheckDatabaseNameForEngine(f.engine, f.name); err != nil {
		return databaseResource{}, newValidationError("%s", err)
	}
	if example, ok := pinnedVersionExample[f.engine]; ok {
		if f.version != "" && f.version != "latest" && strings.HasPrefix(example, "v") != strings.HasPrefix(f.version, "v") {
			return databaseResource{}, newValidationError("--version for %s must be a pinned release tag such as %q", f.engine, example)
		}
	}
	if f.existingVolume != "" && f.existingVolume != "reuse" && f.existingVolume != "discard" {
		return databaseResource{}, newValidationError("--existing-volume must be reuse or discard")
	}
	if f.tls != "" || f.auth != "" {
		if f.engine != engineParamRedis && f.engine != engineParamValkey && f.engine != engineParamKeyDB {
			return databaseResource{}, newValidationError("--tls and --password apply to redis, valkey and keydb only")
		}
		if !slices.Contains([]string{"", "required", "optional", "off"}, f.tls) {
			return databaseResource{}, newValidationError("--tls must be required, optional or off")
		}
		if !slices.Contains([]string{"", "auto", "none"}, f.auth) {
			return databaseResource{}, newValidationError("--password must be auto or none")
		}
	}
	plan := databaseResource{Name: f.name, Engine: f.engine, Version: f.version, ExistingVolume: f.existingVolume, TLS: f.tls, Auth: f.auth}
	// Left unset, NodeID is omitted on the wire, so the control plane may auto-place the database.
	if f.nodeIDSet {
		plan.NodeID = f.nodeID
	}
	return plan, nil
}

// Sends only the fields the endpoint accepts; stdin is read only with --interactive.
func runDatabasesCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs := flag.NewFlagSet(prog+" databases create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var tokenFlag, apiURLFlag, profileFlag, name, engine, version, nodeID, existingVolume, tlsMode, authMode string
	var jsonOut, interactive, wait, noWait bool
	var backup createBackupFlags
	fs.StringVar(&backup.schedule, "backup-schedule", "", "cron schedule for automatic backups, e.g. \"0 3 * * *\""+scheduleWordsHelp)
	fs.StringVar(&backup.target, "backup-target", "", "backup target id for --backup-schedule (default: the only target)")
	fs.StringVar(&name, "name", "", "database name (required)")
	fs.StringVar(&engine, "engine", "", "database engine: "+strings.Join(supportedEngineParams, ", ")+" (required)")
	fs.StringVar(&version, "version", "", "engine version, e.g. \"16\"; postgres also takes \"<major>-pgvector\", \"<major>-timescaledb\" or \"<major>-postgis\", e.g. \"17-timescaledb\" (optional: omit or \"latest\" to let the control plane pick the newest stable supported version)")
	fs.StringVar(&nodeID, "node-id", "", "node to place this database on (default: auto-placed on the least-loaded registered node, or the local node if only one exists)")
	fs.StringVar(&existingVolume, "existing-volume", "", "when a deleted database of this name left its data volume behind: reuse (attach the old data) or discard (delete it, start empty); stored with the database, without it creation stops at a leftover volume until you choose")
	fs.StringVar(&tlsMode, "tls", "", "redis, valkey, keydb: required (TLS port only), optional (TLS and a plain private port) or off")
	fs.StringVar(&authMode, "password", "", "redis, valkey, keydb: auto (generate and seal a password) or none (default)")
	fs.StringVar(&tokenFlag, "token", "", "API token (overrides "+apiTokenEnvHelp+" and the credentials file)")
	fs.StringVar(&apiURLFlag, "api-url", "", "control plane API base URL (overrides "+apiURLEnvHelp+" and the credentials file, default "+defaultAPIURL+")")
	fs.StringVar(&profileFlag, "profile", "", "named credentials profile to read (overrides "+envProfile+", default \""+defaultProfile+"\")")
	fs.BoolVar(&jsonOut, "json", false, "print the created database as JSON to stdout and nothing else")
	outputFlagP, queryFlagP := bindOutputQueryFlags(fs)
	fs.BoolVar(&interactive, "interactive", false, "run a step-by-step wizard instead of specifying flags: prompts for name, engine, version, resource limits, public access, and a backup schedule, then creates the database via the API")
	fs.BoolVar(&wait, "wait", false, "wait for readiness (the default), printing each provisioning step")
	fs.BoolVar(&noWait, "no-wait", false, "return as soon as the database is recorded instead of waiting until it is ready")
	fs.BoolVar(&interactive, "i", false, "shorthand for --interactive")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesCreateUsage(prog)) }

	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	if interactive {
		if fs.NArg() > 0 || name != "" || engine != "" || version != "" || backup != (createBackupFlags{}) {
			return reportError(stdout, stderr, jsonOut, newValidationError("--interactive runs its own step-by-step prompts and cannot be combined with --name, --engine, --version or the backup flags"))
		}
		return runDatabasesCreateWizard(stdin, stdout, stderr, credentialFlags{Token: tokenFlag, APIURL: apiURLFlag, Profile: profileFlag}, of, lookupEnv, prog)
	}

	if fs.NArg() > 1 || (fs.NArg() == 1 && name != "" && name != fs.Arg(0)) {
		return reportError(stdout, stderr, jsonOut, newValidationError("databases create takes one name, got %q as an extra argument", fs.Arg(fs.NArg()-1)))
	}
	if fs.NArg() == 1 {
		name = fs.Arg(0)
	}

	if err := resolveRefFlags(prog, fs, jsonOut, stderr); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	var nodeIDSet bool
	fs.Visit(func(fl *flag.Flag) {
		if fl.Name == "node-id" {
			nodeIDSet = true
		}
	})

	plan, err := planDatabaseCreate(createDatabaseFlags{name: name, engine: engine, version: version, nodeID: nodeID, nodeIDSet: nodeIDSet, existingVolume: existingVolume, tls: tlsMode, auth: authMode})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	words, werr := scheduleFromWords("backup-schedule", &backup.schedule)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	if err := backup.check(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	profile := resolveProfile(profileFlag, lookupEnv)
	client := NewClient(resolveAPIURL(apiURLFlag, lookupEnv, prog, profile), resolveToken(tokenFlag, lookupEnv, prog, profile))
	if err := backup.apply(context.Background(), client, prog, &plan); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	created, err := client.CreateDatabase(context.Background(), plan)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create database %q: %w", name, err))
	}
	// The response is built before the reconciler acts, so report the TLS mode that was asked for.
	if plan.TLS != "" {
		created.TLSEnabled = plan.TLS != "off"
	}
	if created.AutoPlaced && !jsonOut {
		_, _ = fmt.Fprintf(stderr, "database %q auto-placed on node %q (simple spread scheduling)\n", created.Name, created.NodeID)
	}

	words.print(stderr, "")
	next := nextCommand(prog, "databases", "status", created.Name)
	if err := renderResult(stdout, of.Format, of.Query, withNext{created, next}, func() {
		_, _ = fmt.Fprintf(stderr, "database %q created\n", created.Name)
		printDatabaseHuman(stdout, created)
		// Waiting answers what "databases status" would, so only --no-wait suggests it.
		if noWait && !wait {
			printNext(stderr, next)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if noWait && !wait {
		return exitOK
	}
	progress := stderr
	if jsonOut {
		progress = io.Discard
	}
	code := waitProvision(context.Background(), client, created.Name, progress, lookupEnv)
	if code == exitOK && !jsonOut {
		printLinkNext(context.Background(), client, prog, created.Name, stderr)
	}
	return code
}

// wantsDatabaseURL is true when a SQL database is about to be linked to an app with no DATABASE_URL,
// whose default name would be <NAME>_DATABASE_URL. Any failed lookup says no.
func wantsDatabaseURL(ctx context.Context, client *Client, database, app string) bool {
	const key = "DATABASE_URL"
	db, err := client.GetDatabase(ctx, database)
	if err != nil {
		return false
	}
	switch db.Engine {
	case engineParamPostgres, engineParamMySQL, engineParamMariaDB:
	default:
		return false
	}
	links, err := client.ListAppConnections(ctx, app)
	if err != nil {
		return false
	}
	if slices.ContainsFunc(links, func(l apiclient.AppConnectionResource) bool { return l.EnvVar == key }) {
		return false
	}
	res, err := client.GetApp(ctx, app)
	if err != nil {
		return false
	}
	_, plain := res.Env[key]
	_, vault := res.VaultEnv[key]
	attached := res.DatabaseAttachment != nil && res.DatabaseAttachment.EnvVar == key
	return !plain && !vault && !attached && !slices.Contains(res.SecretEnv, key)
}

// printLinkNext names the command that connects a ready database, filling in the app when there is only one.
func printLinkNext(ctx context.Context, client *Client, prog, database string, w io.Writer) {
	app := "APP"
	if apps, err := client.ListApps(ctx); err == nil && len(apps) == 1 {
		app = apps[0].Name
	}
	words := []string{"databases", "link", database, app, "--apply"}
	if app != "APP" && wantsDatabaseURL(ctx, client, database, app) {
		words = append(words, "--env-var", "DATABASE_URL")
	}
	printNext(w, nextCommand(prog, words...))
}

func databasesCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases create --name NAME --engine ENGINE [--version VERSION] [flags]
  %[1]s databases create --interactive

Creates a managed database's desired state. Creating a postgres database
here always succeeds; the reconciler will refuse to actually start it
until secrets exist, and reports that as a real condition, check
"%[1]s databases get <name>" or GET /api/v1/databases/{name}/status
directly.

Flags:
  --name string           database name (required; or pass it as an argument)
  --engine string        database engine: %[5]s (required)
  --version string      engine version, e.g. "16" (optional: omitted picks the newest stable). postgres also takes
                                    "<major>-pgvector", "<major>-timescaledb" or "<major>-postgis", e.g. "17-pgvector";
                                    meilisearch and qdrant take "v"-prefixed tags, e.g. "v1.55"; typesense e.g. "30.2";
                                    documentdb e.g. "pg17-1.2.0"
  --node-id string        node to place this database on; omitted auto-places it on the
                                    least-loaded registered node (or the local node if only one exists)
  --existing-volume string  reuse or discard the data volume a deleted database of this name
                                    left behind (create is refused until you choose, when one exists)
  --tls string            redis, valkey, keydb: required (TLS port only), optional (TLS plus a plain private port) or off
  --password string       redis, valkey, keydb: auto (generate and seal a password) or none (default)
  --backup-schedule CRON  back the database up on this schedule, e.g. "0 3 * * *"
  --backup-target ID      where those backups go (default: the only backup target)
  --wait                   wait until the database is ready or fails (the default), printing each step
  --no-wait                return as soon as the database is recorded
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the created database as JSON to stdout, nothing else
  --interactive, -i    run a step-by-step wizard: prompts for name, engine,
                             version, resource limits, public access, and a
                             backup schedule, then creates the database via
                             the API. Cannot be combined with --name,
                             --engine, or --version.
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, strings.Join(supportedEngineParams, ", "))
}
