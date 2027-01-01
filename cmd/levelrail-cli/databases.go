package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func runDatabases(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, databasesUsage(prog))
		return exitUsage
	}

	sub, rest := args[0], args[1:]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, databasesUsage(prog))
		return exitOK
	case "create":
		return runDatabasesCreate(prog, rest, stdout, stderr, lookupEnv, os.Stdin)
	case "connect":
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			return runDatabasesConnectManaged(prog, rest, stdout, stderr, lookupEnv)
		}
		return runDatabasesConnect(prog, rest, os.Stdin, stdout, stderr, lookupEnv)
	case "tunnel":
		return runDatabasesTunnel(prog, rest, stdout, stderr, lookupEnv)
	case "adopt":
		return runDatabasesAdopt(prog, rest, os.Stdin, stdout, stderr, lookupEnv)
	case "import-hosted":
		return runDatabasesImportHosted(prog, rest, os.Stdin, stdout, stderr, lookupEnv)
	case "schema-history":
		return runDatabasesSchemaHistory(prog, rest, stdout, stderr, lookupEnv)
	case "query-chart":
		return runDatabasesQueryChart(prog, rest, stdout, stderr, lookupEnv)
	case "sql-report":
		return runDatabasesSQLReport(prog, rest, stdout, stderr, lookupEnv)
	case "from-sqlite":
		return runDatabasesFromSqlite(prog, rest, stdout, stderr, lookupEnv)
	case "external-backups":
		return runDatabasesExternalBackups(prog, rest, stdout, stderr, lookupEnv)
	case "probe":
		return runDatabasesProbe(prog, rest, stdout, stderr, lookupEnv)
	case "notes":
		return runDatabasesNotes(prog, rest, stdout, stderr, lookupEnv)
	case "list":
		return runDatabasesList(prog, rest, stdout, stderr, lookupEnv)
	case "open":
		return runDashboardOpen(prog, "databases", "database name", rest, stdout, stderr, lookupEnv)
	case "get":
		return runDatabasesGet(prog, rest, stdout, stderr, lookupEnv)
	case "delete":
		return runDatabasesDelete(prog, rest, stdout, stderr, lookupEnv)
	case "provision-stream":
		return runDatabasesProvisionStream(prog, rest, stdout, stderr, lookupEnv)
	case "status":
		return runDatabasesStatus(prog, rest, stdout, stderr, lookupEnv)
	case "stop":
		return runDatabasesStop(prog, rest, stdout, stderr, lookupEnv)
	case "restore-test":
		return runDatabasesRestoreTest(prog, rest, stdout, stderr, lookupEnv)
	case "drill":
		return runDatabasesDrill(prog, rest, stdout, stderr, lookupEnv)
	case "start":
		return runDatabasesStart(prog, rest, stdout, stderr, lookupEnv)
	case "sleep", "wake":
		return runDatabasesSleepVerb(args[0], prog, rest, stdout, stderr, lookupEnv)
	case "bulk":
		return runDatabasesBulk(prog, rest, stdout, stderr, lookupEnv)
	case "resource-recommendation":
		return runDatabasesResourceRecommendation(prog, rest, stdout, stderr, lookupEnv)
	case "health":
		return runDatabasesHealth(prog, rest, stdout, stderr, lookupEnv)
	case "schema-export":
		return runDatabasesSchemaExport(prog, rest, stdout, stderr, lookupEnv)
	case "restore-estimate":
		return runDatabasesRestoreEstimate(prog, rest, stdout, stderr, lookupEnv)
	case "backup-days":
		return runDatabasesBackupDays(prog, rest, stdout, stderr, lookupEnv)
	case "report":
		return runDatabasesReport(prog, rest, stdout, stderr, lookupEnv)
	case "growth":
		return runDatabasesGrowth(prog, rest, stdout, stderr, lookupEnv)
	case "metrics":
		return runDatabasesMetrics(prog, rest, stdout, stderr, lookupEnv)
	case "logs":
		return runDatabasesLogs(prog, rest, stdout, stderr, lookupEnv)
	case "slow-queries":
		return runDatabasesSlowQueries(prog, rest, stdout, stderr, lookupEnv)
	case "ask":
		return runDatabasesAsk(prog, rest, stdout, stderr, lookupEnv)
	case "query":
		return runDatabasesQuery(prog, rest, stdout, stderr, lookupEnv)
	case "schema":
		return runDatabasesSchema(prog, rest, stdout, stderr, lookupEnv)
	case "move-env":
		return runDatabasesMoveEnv(prog, rest, stdout, stderr, lookupEnv)
	case "tag":
		return runDatabasesTag(prog, rest, stdout, stderr, lookupEnv)
	case "untag":
		return runDatabasesUntag(prog, rest, stdout, stderr, lookupEnv)
	case "tags":
		return runDatabasesTags(prog, rest, stdout, stderr, lookupEnv)
	case "set-project":
		return runDatabasesSetProject(prog, rest, stdout, stderr, lookupEnv)
	case "clear-project":
		return runDatabasesClearProject(prog, rest, stdout, stderr, lookupEnv)
	case "set-node":
		return runDatabasesSetNode(prog, rest, stdout, stderr, lookupEnv)
	case "clear-node":
		return runDatabasesClearNode(prog, rest, stdout, stderr, lookupEnv)
	case "public-access":
		return runDatabasesPublicAccess(prog, rest, stdout, stderr, lookupEnv)
	case "copies":
		return runDatabasesCopies(prog, rest, stdout, stderr, lookupEnv)
	case "replica":
		return runDatabasesReplica(prog, rest, stdout, stderr, lookupEnv)
	case "restore-preview", "branch-capabilities", "keys":
		return runDatabasesParity(prog, sub, rest, stdout, stderr, lookupEnv)
	case "pending-settings":
		return runDatabasesPendingSettings(prog, rest, stdout, stderr, lookupEnv)
	case "drill-assert":
		return runDatabasesDrillAssert(prog, rest, stdout, stderr, lookupEnv)
	case "maintain":
		return runDatabasesMaintain(prog, rest, stdout, stderr, lookupEnv)
	case "link-login":
		return runDatabasesLinkLogin(prog, rest, stdout, stderr, lookupEnv)
	case "pooler":
		return runDatabasesPooler(prog, rest, stdout, stderr, lookupEnv)
	case "collation":
		return runDatabasesCollation(prog, rest, os.Stdin, stdout, stderr, lookupEnv)
	case "extensions":
		return runDatabasesExtensions(prog, rest, stdout, stderr, lookupEnv)
	case "params":
		return runDatabasesParams(prog, rest, stdout, stderr, lookupEnv)
	case "pull":
		return runDatabasesPull(prog, rest, stdout, stderr, lookupEnv)
	case "export":
		return runDatabasesExport(prog, rest, stdout, stderr, lookupEnv)
	case "import":
		return runDatabasesImport(prog, rest, os.Stdin, stdout, stderr, lookupEnv)
	case "import-csv":
		return runDatabasesImportCSV(prog, rest, os.Stdin, stdout, stderr, lookupEnv)
	case "clone":
		return runDatabasesClone(prog, rest, stdout, stderr, lookupEnv)
	case "integrations":
		return runDatabasesIntegrations(prog, rest, stdout, stderr, lookupEnv)
	case "branch":
		return runDatabasesBranch(prog, rest, stdout, stderr, lookupEnv)
	case "masking":
		return runDatabasesMasking(prog, rest, stdout, stderr, lookupEnv)
	case "rotate-password":
		return runDatabasesRotatePassword(prog, rest, stdout, stderr, lookupEnv)
	case "credentials":
		return runDatabasesCredentials(prog, rest, stdout, stderr, lookupEnv)
	case "connection-string":
		return runDatabasesConnectionString(prog, rest, stdout, stderr, lookupEnv)
	case "users":
		return runDatabasesUsers(prog, rest, stdout, stderr, lookupEnv)
	case "access":
		return runDatabasesAccess(prog, rest, stdout, stderr, lookupEnv)
	case "network":
		return runDatabasesNetwork(prog, rest, stdout, stderr, lookupEnv)
	case "engine-stats":
		return runDatabasesEngineStats(prog, rest, stdout, stderr, lookupEnv)
	case "diff":
		return runDatabasesDiff(prog, rest, stdout, stderr, lookupEnv)
	case "lint":
		return runDatabasesLint(prog, rest, stdout, stderr)
	case "sessions":
		return runDatabasesSessions(prog, rest, stdout, stderr, lookupEnv)
	case "unblock":
		return runDatabasesUnblock(prog, rest, stdout, stderr, lookupEnv)
	case "index-fix":
		return runDatabasesIndexFix(prog, rest, stdout, stderr, lookupEnv)
	case "advisor":
		return runDatabasesAdvisor(prog, rest, stdout, stderr, lookupEnv)
	case "explorer":
		return runDatabasesExplorer(prog, rest, stdout, stderr, lookupEnv)
	case "dynamo":
		return runDatabasesDynamo(prog, rest, stdout, stderr, lookupEnv)
	case "mongo":
		return runDatabasesMongo(prog, rest, stdout, stderr, lookupEnv)
	case "rows":
		return runDatabasesRows(prog, rest, stdout, stderr, lookupEnv)
	case "redis-usage":
		return runDatabasesRedisUsage(prog, rest, stdout, stderr, lookupEnv)
	case "redis":
		return runDatabasesRedis(prog, rest, stdout, stderr, lookupEnv)
	case "audit":
		return runDatabasesAudit(prog, rest, stdout, stderr, lookupEnv)
	case "query-history":
		return runDatabasesQueryHistory(prog, rest, stdout, stderr, lookupEnv)
	case "saved-queries":
		return runDatabasesSavedQueries(prog, rest, stdout, stderr, lookupEnv)
	case "sql-schedules":
		return runDatabasesSQLSchedules(prog, rest, stdout, stderr, lookupEnv)
	case "set-resources":
		return runDatabasesSetResources(prog, rest, stdout, stderr, lookupEnv)
	case "set-version":
		return runDatabasesSetVersion(prog, rest, stdout, stderr, lookupEnv)
	case "upgrade-rehearsal":
		return runDatabasesUpgradeRehearsal(prog, rest, stdout, stderr, lookupEnv)
	case "major-upgrade":
		return runDatabasesMajorUpgrade(prog, rest, stdout, stderr, lookupEnv)
	case "major-upgrades":
		return runDatabasesMajorUpgrades(prog, rest, stdout, stderr, lookupEnv)
	case "major-upgrade-rollback":
		return runDatabasesMajorUpgradeRollback(prog, rest, stdout, stderr, lookupEnv)
	case "major-upgrade-discard":
		return runDatabasesMajorUpgradeDiscard(prog, rest, stdout, stderr, lookupEnv)
	case "upgrades":
		return runDatabasesUpgrades(prog, rest, stdout, stderr, lookupEnv)
	case "versions":
		return runDatabasesVersions(prog, rest, stdout, stderr, lookupEnv)
	case "catalog":
		return runDatabasesCatalog(prog, rest, stdout, stderr, lookupEnv)
	case "upgrade-policy":
		return runDatabasesUpgradePolicy(prog, rest, stdout, stderr, lookupEnv)
	case "upgrade-now":
		return runDatabasesUpgradeNow(prog, rest, stdout, stderr, lookupEnv)
	case "restart":
		return runDatabasesRestart(prog, rest, stdout, stderr, lookupEnv)
	case "link":
		return runDatabasesLink(prog, rest, stdout, stderr, lookupEnv)
	case "links":
		return runDatabasesLinks(prog, rest, stdout, stderr, lookupEnv)
	case "switch":
		return runDatabasesSwitch(prog, rest, stdout, stderr, lookupEnv)
	case "retire":
		return runDatabasesRetire(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown databases subcommand %q\n\n", prog, sub)
		_, _ = fmt.Fprint(stderr, databasesUsage(prog))
		return exitUsage
	}
}

func databasesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases create [flags]     create a managed database
  %[1]s databases notes <name> [--description TEXT] [--notes-file F|-] [flags]  show or change a database's description and notes
  %[1]s databases create --interactive  guided, step-by-step creation
  %[1]s databases sessions <name> [--blocked]  live sessions and who blocks whom (Postgres, MySQL, MariaDB)
  %[1]s databases sessions cancel|end <name> <pid> [--yes --started T --statement ID]  stop a statement or a connection
  %[1]s databases sessions timeouts <name> [--set k=v --expect k=old --yes]  timeouts that stop it returning
  %[1]s databases unblock <name> [--yes --session PID --started T]  show the root blocker, then end it
  %[1]s databases connect --name N --engine E --host H [flags]  connect an existing database where it is, no data moved (--password-stdin, --test)
  %[1]s databases connect --url-stdin | --url CONNECTION_STRING [--name N] [--save-anyway] [--test]  connect a hosted database (Neon, RDS, Supabase, Atlas, ...) from its connection string; tested before it is saved
  %[1]s databases connect <name> [--user U] [--launch] [flags]  tunnel to a managed database, print a connection string, optionally start psql, mysql or redis-cli
  %[1]s databases tunnel <name> [--port N] [--bind ADDR] [flags]  open a local port to a managed database through the control plane
  %[1]s databases adopt --container C [--node N] [flags]  adopt a running database container without touching it (--list to browse)
  %[1]s databases integrations list <database> [flags]  integration catalog with per card status
  %[1]s databases branch create|ls|show|reset|refresh|promote|protect|rm ...  copy a database into a branch, or from a backup or point in time
  %[1]s databases masking show|set <database> [flags]  column masking rules for anonymized branches and previews
  %[1]s databases pull <name> [--raw] [--latest] [--port N] [flags]  copy a database into a local Docker container (masked unless --raw) and print its URL
  %[1]s databases export <name> [--out FILE|-] [--fresh | --latest] [--wait DURATION] [flags]  write a dump of a database to a file or stdout
  %[1]s databases import <name> --in FILE|- [--force] [--yes] [flags]  restore a dump into a database
  %[1]s databases clone <source> <new-name> [--backup ID] [flags]  new database from a fresh or chosen backup
  %[1]s databases link <name> <app> [--env-var VAR] [--field F] [flags]  connect an app: injects the connection env var
  %[1]s databases links <name> [flags]  list the apps connected to a database
  %[1]s databases switch <from> <to> [--app NAME[:VAR]]... [--dry-run] [flags]  move apps to another database, such as a restored copy
  %[1]s databases retire <name> [--dry-run] [flags]  back up and stop a database that has no known use, never deletes it
  %[1]s databases probe <name> [flags]  re-check an external database's connectivity
  %[1]s databases schema-history <name>     schema changes and the deploys before them
  %[1]s databases query-chart <name> <id>    print a saved query's cached result
  %[1]s databases sql-report <name> <id>     send a scheduled query's result to a channel
  %[1]s databases from-sqlite <app> [flags]  move an app's SQLite file into Postgres
  %[1]s databases external-backups <name> [flags]  back up, schedule and restore-test an external database
  %[1]s databases import-csv <name> [<schema>.]<table> --in FILE|- [--map FILE_COLUMN=TABLE_COLUMN] [--dry-run] [--yes] [flags]  add the rows of a CSV file to a PostgreSQL, MySQL or MariaDB table
  %[1]s databases import-hosted <name> (--from-env VAR | --from-stdin) [--writes-frozen] [--allow-large] [--create-missing-roles] [--dry-run] [flags]  copy a hosted Postgres (Heroku) into this database
  %[1]s databases list [flags]         list databases
  %[1]s databases get <name> [flags]   show one database
  %[1]s databases open <name> [--print]   open its dashboard page
  %[1]s databases status <name> [flags]   show a database's current reconcile conditions
  %[1]s databases provision-stream <name> [flags]   follow a new database's provisioning live
  %[1]s databases delete <name> [flags]  stop and remove a database, keep its data volume (--force if apps use it)
  %[1]s databases stop <name> [flags]     stop a database's container, keep its data
  %[1]s databases start <name> [flags]    bring a stopped database's container back
  %[1]s databases restart <name> [flags]  replace a database's container, keep its data
  %[1]s databases sleep <name> [flags]    put a database to sleep ("sleep status <name>" shows blockers)
  %[1]s databases wake <name> [flags]     wake a sleeping database
  %[1]s databases restore-test <name> [flags]  restore the newest backup into a throwaway container and report ok or failed
  %[1]s databases drill schedule|history <name> [flags]  unattended restore drill cadence and its pass or fail trend
  %[1]s databases bulk start|stop|backup <names...|--selector S> [--dry-run] [--confirm-count N]  one audited call for many databases
  %[1]s databases resource-recommendation <name> [flags]  suggest memory/CPU limits from historical usage
  %[1]s databases metrics <name> --metric NAME [flags]  query a database's metric time series
  %[1]s databases health <name> [flags]   latest connections, cache hit ratio and long running queries
  %[1]s databases growth <name> [--days N] [flags]  table and index size history of a Postgres or MySQL database
  %[1]s databases schema-export <name> [--format markdown|mermaid]  export tables and foreign keys as a document
  %[1]s databases restore-estimate <name>  median time of past successful restores
  %[1]s databases backup-days <name> [--days N]  backup runs per day, gaps included
  %[1]s databases report <name> [--file PATH]  size, growth, backup, drill and slow query report
  %[1]s databases logs <name> [flags]     search a database's stored log entries
  %[1]s databases slow-queries <name> [flags]  list a Postgres/MySQL database's slow query log
  %[1]s databases schema <name> [--columns] [flags]  browse schemas, tables, columns, indexes
  %[1]s databases query <name> --sql "select ..." [flags]  run a read-only statement (--write, --explain)
  %[1]s databases ask <name> "<question>"  print SQL for a question, never runs it (status, enable, disable <name>)
  %[1]s databases set-project <name> <project-id> [flags]  move a database into a project
  %[1]s databases move-env <name> <environment-id> [--confirm] [flags]  move a database to another environment
  %[1]s databases clear-project <name> [flags]  remove a database's project assignment
  %[1]s databases set-node <name> <node-id> [flags]  move a database to another node
  %[1]s databases clear-node <name> [flags]  move a database back to the local node
  %[1]s databases copies list|add|remove <name> [flags]  PostgreSQL read copies in other zones
  %[1]s databases replica promote <name> --node ID --fence P  promote a read replica to primary
  %[1]s databases public-access set <name> [flags]    expose a database on a host port
  %[1]s databases public-access clear <name> [flags]  return a database to internal-network-only
  %[1]s databases credentials <name> [flags]  print the owner password (owner only, audited)
  %[1]s databases users list|create|rotate|disable|enable|delete|app-login-create|app-login-delete <name> ...  manage database logins
  %[1]s databases rotate-password <name> [--link-copies] [--leave-copies] [--dry-run|--status|--every-days N] [flags]  rotate the owner password, restart linked apps
  %[1]s databases access temp|list|revoke|who|grant <name> ...  temporary credentials and who can access
  %[1]s databases network show|allow|deny|make-private|scope|tls <name> ...  reachability, allowed sources, scope, TLS
  %[1]s databases engine-stats <name> [flags]  live counts for a search engine or Memcached database
  %[1]s databases diff <database> <other> [--sql] [--exit-code] [flags]  compare two PostgreSQL schemas and print the SQL that makes the first match the second (never run)
  %[1]s databases lint [--dialect mysql] [--fail-on warn|critical] <file.sql ...|->  check migration SQL locally for data loss and locking
  %[1]s databases index-fix <name> [--drop <index>|--add|--undo <id>]   apply or undo an index change
  %[1]s databases advisor <name> [--severity warn] [--sql] [--refresh] [flags]  read-only performance findings and suggested fixes (Postgres, MySQL, MariaDB, MongoDB), --sql prints only the SQL (needs query access)
  %[1]s databases explorer capabilities <name> [flags]  which explorer features the engine supports and the viewer limits
  %[1]s databases dynamo tables|query|scan <name> ...  read-only DynamoDB local tables and items
  %[1]s databases mongo collections|find <name> ...  read-only MongoDB collections and documents
  %[1]s databases redis info|slowlog|clients <name> [flags]  INFO sections, slow commands and connected clients of a Redis-family database
  %[1]s databases redis-usage <name> [flags]  memory by key prefix, biggest keys, keys without expiry and the eviction policy
  %[1]s databases redis write <name> delete|expire|persist|set <key> --yes [flags]  change one Redis key (root)
  %[1]s databases rows edit <name> <schema> <table> --changes FILE|- (--dry-run | --yes)  update, insert or delete table rows (root)
  %[1]s databases audit <name> [--principal ID] [--action A] [--since 24h] [flags]  explorer statement audit (root)
  %[1]s databases query-history list|clear <name> ...  your recent statements (clear needs --yes)
  %[1]s databases saved-queries list|add|delete <name> ...  your saved statements (delete needs --yes)
  %[1]s databases sql-schedules list|add|edit|run|runs|pause|resume|delete <name> ...  run a statement on a cron schedule and see each run
  %[1]s databases set-resources <name> [--memory 512Mi] [--cpu 0.5] [flags]  apply memory/CPU limits
  %[1]s databases set-version <name> <version> [flags]  minor or patch image change, same data
  %[1]s databases major-upgrade <name> --version V [flags]  guarded Postgres, MySQL or MariaDB major upgrade with rollback snapshot
  %[1]s databases upgrade-rehearsal <name> [--version V | --cancel]  rehearse a major upgrade on a throwaway copy
  %[1]s databases major-upgrades <name> [flags]  list a database's major upgrade attempts
  %[1]s databases collation check|fix|stop <name> [flags]   Find and rebuild text indexes after the image's base system changed
  %[1]s databases extensions list|enable|disable <name> [ext] [flags]  PostgreSQL extensions (vector, postgis, pg_trgm)
  %[1]s databases major-upgrade-rollback <name> <id> [flags]  restore the pre-upgrade data
  %[1]s databases major-upgrade-discard <name> <id> [flags]  delete a rollback snapshot to free disk
  %[1]s databases upgrades [<name>] [flags]  available versions, security and end-of-life status, upgrade history
  %[1]s databases versions <engine> [--refresh]  versions with channel and end-of-life date, live lookup
  %[1]s databases catalog status|refresh|set  where the version catalog comes from and how fresh it is
  %[1]s databases upgrade-policy <name>|--platform [flags]  automatic patch/minor upgrades in a maintenance window
  %[1]s databases upgrade-now <name> <version> [--wait] [flags]  backup, upgrade, health check, revert on failure, now

Run "%[1]s databases <subcommand> -h" for a subcommand's own flags.
`, prog)
}
