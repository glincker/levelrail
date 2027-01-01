// tag: d138f76d8402

package main

import (
	"fmt"
	"io"
	"os"
)

// runApps dispatches "apps <verb> [flags]" to one of create/list/get.
func runApps(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsUsage(prog))
		return exitOK
	case "quiet":
		return runAppsQuiet(prog, args[1:], stdout, stderr, lookupEnv)
	case "drill":
		return runAppsDrill(prog, args[1:], stdout, stderr, lookupEnv)
	case "create":
		return runAppsCreate(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "list":
		return runAppsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "get", "show":
		return runAppsGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "registry-login":
		return runAppsRegistryLogin(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin) //nolint:gosec // same guard as below
	case "deploy":
		return runAppsDeploy(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "wait":
		return runAppsWait(prog, args[1:], stdout, stderr, lookupEnv)
	case "pin", "unpin":
		return runAppsPin(prog, args[0] == "pin", args[1:], stdout, stderr, lookupEnv)
	case "deploy-compose":
		return runAppsDeployCompose(prog, args[1:], stdout, stderr, lookupEnv)
	case "detect":
		return runAppsDetect(prog, args[1:], stdout, stderr, lookupEnv)
	case "from-run":
		return runAppsFromRun(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "init":
		return runAppsInit(prog, args[1:], stdout, stderr, lookupEnv)
	case "validate":
		return runAppsValidate(prog, args[1:], stdout, stderr, lookupEnv)
	case "validate-spec":
		return runAppsValidateSpec(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "addresses":
		return runAppsAddresses(prog, args[1:], stdout, stderr, lookupEnv)
	case "listening-ports":
		return runAppsListeningPorts(prog, args[1:], stdout, stderr, lookupEnv)
	case "next-advisor":
		return runAppsNextAdvisor(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy-spec":
		return runAppsDeploySpec(prog, args[1:], stdout, stderr, lookupEnv)
	case "group":
		return runAppsGroup(prog, args[1:], stdout, stderr, lookupEnv)
	case "processes":
		return runAppsProcesses(prog, args[1:], stdout, stderr, lookupEnv)
	case "hook-runs":
		return runAppsHookRuns(prog, args[1:], stdout, stderr, lookupEnv)
	case "api-collection":
		return runAppsAPICollection(prog, args[1:], stdout, stderr, lookupEnv)
	case "dockerfile":
		return runAppsDockerfile(prog, args[1:], stdout, stderr, lookupEnv)
	case "api-changes":
		return runAppsAPIChanges(prog, args[1:], stdout, stderr, lookupEnv)
	case "load-check":
		return runAppsLoadCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "queues":
		if len(args) > 1 && args[1] == "history" {
			return runAppsQueuesHistory(prog, args[2:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
		}
		return runAppsQueues(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "rollback":
		return runAppsRollback(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "freeze":
		return runAppsFreeze(prog, args[1:], stdout, stderr, lookupEnv)
	case "expiry":
		return runAppsExpiry(prog, args[1:], stdout, stderr, lookupEnv)
	case "audit":
		return runAppsAudit(prog, args[1:], stdout, stderr, lookupEnv)
	case "start-order":
		return runAppsStartOrder(prog, args[1:], stdout, stderr, lookupEnv)
	case "start-after":
		return runAppsStartAfter(prog, args[1:], stdout, stderr, lookupEnv)
	case "identity":
		return runAppsIdentity(prog, args[1:], stdout, stderr, lookupEnv)
	case "helpers":
		return runAppsHelpers(prog, args[1:], stdout, stderr, lookupEnv)
	case "inbox":
		return runAppsInbox(prog, args[1:], stdout, stderr, lookupEnv)
	case "devices":
		return runAppsDevices(prog, args[1:], stdout, stderr, lookupEnv)
	case "restart-history":
		return runAppsRestartHistory(prog, args[1:], stdout, stderr, lookupEnv)
	case "restart-schedule":
		return runAppsRestartSchedule(prog, args[1:], stdout, stderr, lookupEnv)
	case "incident":
		return runAppsIncident(prog, args[1:], stdout, stderr, lookupEnv)
	case "links":
		return runAppsLinks(prog, args[1:], stdout, stderr, lookupEnv)
	case "office-hours":
		return runAppsOfficeHours(prog, args[1:], stdout, stderr, lookupEnv)
	case "protect", "unprotect":
		return runAppsProtect(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	case "lock", "unlock", "publish":
		return runAppsLock(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	case "ci":
		return runAppsCI(prog, args[1:], stdout, stderr, lookupEnv)
	case "github-actions":
		return runAppsGitHubActions(prog, args[1:], stdout, stderr, lookupEnv)
	case "schedule":
		return runAppsSchedule(prog, args[1:], stdout, stderr, lookupEnv)
	case "settings":
		return runAppsSettings(prog, args[1:], stdout, stderr, lookupEnv)
	case "auto-rollback":
		return runAppsAutoRollback(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "autoscale":
		return runAppsAutoscale(prog, args[1:], stdout, stderr, lookupEnv)
	case "build-hooks":
		return runAppsBuildHooks(prog, args[1:], stdout, stderr, lookupEnv)
	case "auto-update":
		return runAppsAutoUpdate(prog, args[1:], stdout, stderr, lookupEnv)
	case "git-sources":
		return runAPICmd(prog, appsGitSourcesCommand(), args[1:], stdout, stderr, lookupEnv)
	case "access-search":
		return runAPICmd(prog, appsAccessSearchCommand(), args[1:], stdout, stderr, lookupEnv)
	case "reclaim-limit":
		return runAppsReclaimLimit(prog, args[1:], stdout, stderr, lookupEnv)
	case "sleep":
		return runAppsSleep(prog, args[1:], stdout, stderr, lookupEnv)
	case "urls":
		return runAppsURLs(prog, args[1:], stdout, stderr, lookupEnv)
	case "game-status":
		return runAppsGameStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "status-page":
		return runAppsStatusPage(prog, args[1:], stdout, stderr, lookupEnv)
	case "login-gate":
		return runAppsLoginGate(prog, args[1:], stdout, stderr, lookupEnv)
	case "guest-link":
		return runAppsGuestLink(prog, args[1:], stdout, stderr, lookupEnv)
	case "cdn":
		return runAppsCDN(prog, args[1:], stdout, stderr, lookupEnv)
	case "abuse":
		return runAppsAbuse(prog, args[1:], stdout, stderr, lookupEnv)
	case "access":
		return runAppsAccess(prog, args[1:], stdout, stderr, lookupEnv)
	case "auto-host":
		return runAppsAutoHost(prog, args[1:], stdout, stderr, lookupEnv)
	case "runtime":
		return runAppsRuntime(prog, args[1:], stdout, stderr, lookupEnv)
	case "visitors":
		return runAppsVisitors(prog, args[1:], stdout, stderr, lookupEnv)
	case "traces":
		return runAppsTraces(prog, args[1:], stdout, stderr, lookupEnv)
	case "log-budget":
		return runAppsLogBudget(prog, args[1:], stdout, stderr, lookupEnv)
	case "log-pipeline":
		return runAppsLogPipeline(prog, args[1:], stdout, stderr, lookupEnv)
	case "tracing":
		return runAppsTracing(prog, args[1:], stdout, stderr, lookupEnv)
	case "errors":
		return runAppsErrors(prog, args[1:], stdout, stderr, lookupEnv)
	case "error-tracking":
		return runAppsErrorTracking(prog, args[1:], stdout, stderr, lookupEnv)
	case "candidate":
		return runAppsCandidate(prog, args[1:], stdout, stderr, lookupEnv)
	case "canary":
		return runAppsCanary(prog, args[1:], stdout, stderr, lookupEnv)
	case "split":
		return runAppsSplit(prog, args[1:], stdout, stderr, lookupEnv)
	case "auto-rollback-slo-burn":
		return runAppsAutoRollbackSLOBurn(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "cancel-superseded":
		return runAppsCancelSuperseded(prog, args[1:], stdout, stderr, lookupEnv)
	case "watch":
		return runAppsWatch(prog, args[1:], stdout, stderr, lookupEnv)
	case "tracking":
		return runAppsTracking(prog, args[1:], stdinSource, stdout, stderr, lookupEnv)
	case "smoke":
		return runAppsSmoke(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy-safety":
		return runAppsDeploySafety(prog, args[1:], stdout, stderr, lookupEnv)
	case "inspect":
		return runAppsInspect(prog, args[1:], stdout, stderr, lookupEnv)
	case "attestation":
		return runAppsAttestation(prog, args[1:], stdout, stderr, lookupEnv)
	case "visual-compare":
		return runAppsVisualCompare(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploys":
		return runAppsDeploys(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "auto-promote":
		return runAppsAutoPromote(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "promote-if-healthy":
		return runAppsPromoteIfHealthy(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "shipped-comments":
		return runAppsShippedComments(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "archive-source":
		return runAppsArchiveSource(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "gate":
		return runAppsGate(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "promote":
		return runAppsPromote(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin) //nolint:gosec // same guard as below
	case "drift":
		return runAppsDrift(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "summary":
		return runAppsSummary(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "changes":
		return runAppsChanges(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "revert":
		return runAppsRevert(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "at":
		return runAppsAt(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "diff":
		return runAppsDiff(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "revert-to":
		return runAppsRevertTo(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "timeline":
		return runAppsTimeline(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "apply":
		return runAppsApply(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "pending-changes":
		return runAppsPendingChanges(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "domains":
		return runAppsDomains(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "streams":
		return runAppsStreams(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "restart":
		return runAppsRestart(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "resume":
		return runAppsResume(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "scale":
		return runAppsScale(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "stops":
		return runAppsStops(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "stop":
		return runAppsStop(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "maintenance":
		return runAppsMaintenance(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "recently-deleted":
		return runAppsRecentlyDeleted(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "purge":
		return runAppsPurge(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "restore":
		return runAppsRestoreDeleted(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "keep":
		return runAppsKeep(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "start":
		return runAppsStart(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "delete":
		return runAppsDelete(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "tree":
		return runAppsTree(prog, args[1:], stdout, stderr, lookupEnv)
	case "status":
		return runAppsStatus(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "diagnose":
		return runAppsDiagnose(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "repair":
		return runAppsRepair(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "preflight":
		return runAppsPreflight(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "resource-recommendation":
		return runAppsResourceRecommendation(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "cost":
		return runAppsCostEstimate(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "exposure", "ports":
		return runAppsExposure(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "open":
		return runOpen(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "open-network":
		return runAppsOpenNetwork(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "aliases":
		return runAppsAliases(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "network":
		return runAppsNetwork(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "export":
		return runAppsExport(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "allow-host":
		return runAppsAllowHost(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "import-repos":
		return runAppsImportRepos(prog, args[1:], stdout, stderr, lookupEnv)
	case "import-bundle":
		return runAppsImportBundle(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "logs":
		return runAppsLogs(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "metrics":
		return runAppsMetrics(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "requests":
		return runAppsRequests(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "resource-usage":
		return runAppsResourceUsage(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "find-bad-release":
		return runAppsFindBadRelease(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "overview":
		return runAppsOverview(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "run":
		return runAppsRun(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "rehearse":
		return runAppsRehearse(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "debug":
		return runAppsDebug(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "exec":
		return runAppsExec(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "console":
		return runAppsConsole(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "tunnel":
		return runAppsTunnel(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "exec-access":
		return runAppsExecAccess(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "log-drain":
		return runAppsLogDrain(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "scheduled-tasks":
		return runAppsScheduledTasks(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "rebuild-schedule":
		return runAppsRebuildSchedule(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "predeploy-suggest":
		return runAppsPredeploySuggest(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "rebuild-platform":
		return runAppsRebuildPlatform(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "health-detect":
		return runAppsHealthDetect(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "rename":
		return runAppsRename(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "base-image":
		return runAppsBaseImage(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "runtimes":
		return runAppsRuntimes(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "sbom":
		return runAppsSBOM(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "scan":
		return runAppsScan(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "cache":
		return runAppsCache(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "backups":
		return runAppsBackups(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "build-cache":
		return runAppsBuildCache(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "build-settings":
		return runAppsBuildSettings(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "sbom-diff":
		return runAppsSBOMDiff(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "vuln-fix":
		return runAppsVulnFix(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "test-gate":
		return runAppsTestGate(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "build-stats":
		return runAppsBuildStats(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "build-speed":
		return runAppsBuildSpeed(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "build-limits":
		return runAppsBuildLimits(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "alerts":
		return runAppsAlerts(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "deploy-notify-targets":
		return runAppsDeployNotifyTargets(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "organizations":
		return runAppsOrganizations(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "projects":
		if hasParityExtra("", args) {
			return runParityExtra(prog, "", args, stdout, stderr, lookupEnv)
		}
		return runAppsProjects(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "environments":
		return runAppsEnvironments(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // args is non-empty here: the len(args)==0 guard above already returned, same as every other case in this switch
	case "move-env":
		return runAppsMoveEnv(prog, args[1:], stdout, stderr, lookupEnv)
	case "set-environment":
		return runAppsSetEnvironment(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin) //nolint:gosec // same guard as above
	case "clear-environment":
		return runAppsClearEnvironment(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin) //nolint:gosec // same guard as above
	case "set-project":
		return runAppsSetProject(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "clear-project":
		return runAppsClearProject(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "placement":
		return runAppsPlacement(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "set":
		return runAppsSet(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "set-node":
		return runAppsSetNode(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "clear-node":
		return runAppsClearNode(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "follow", "unfollow", "follows":
		return runAppsFollow(prog, args[0], args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "previews":
		return runAppsPreviews(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "preview-policy":
		return runAppsPreviewPolicy(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "terminal-recordings":
		return runAppsTerminalRecordings(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "chart-notes":
		return runAppsChartNotes(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "env":
		return runAppsEnv(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "secrets":
		return runAppsSecrets(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "upgrade":
		return runAppsUpgrade(prog, args[1:], stdout, stderr, lookupEnv)
	case "template-upgrade":
		return runAppsTemplateUpgrade(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin) //nolint:gosec // same guard as above
	case "upgrade-plan":
		return runAppsUpgradePlan(prog, args[1:], stdout, stderr, lookupEnv)
	case "analyze":
		return runAppsAnalyze(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "plan":
		return runAppsPlan(prog, args[1:], stdout, stderr, lookupEnv)
	case "git-source":
		return runAppsGitSource(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "webhook-deliveries":
		return runAppsWebhookDeliveries(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "rollout":
		return runAppsRollout(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as below
	case "bulk":
		return runAppsBulk(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin) //nolint:gosec // same guard as below
	case "copy-settings":
		return runAppsCopySettings(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "clone":
		return runAppsClone(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "save-as-template":
		return runAppsSaveAsTemplate(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "rollback-targets":
		return runAppsDeploySafetyVerb(prog, "targets", args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "deploy-search":
		return runAppsDeploySearch(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "image-history":
		return runAppsImageHistory(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "images":
		return runAppsImages(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "storage":
		return runAppsStorage(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "database":
		return runAppsDatabase(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "connect":
		return runAppsConnect(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "disconnect":
		return runAppsDisconnect(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "email":
		return runAppsEmail(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "models":
		return runAppsModels(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "connections":
		return runAppsConnections(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "builds":
		return runAppsBuilds(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "moves":
		return runAppsMoves(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "vault-env":
		return runAppsVaultEnv(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "preview-env":
		return runAppsPreviewEnv(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "branch-env":
		return runAppsBranchEnv(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "commands":
		return runAppsCommands(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "agent-context":
		return runAppsAgentContext(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "contexts":
		return runAppsContexts(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "branch-deploys":
		return runAppsBranchDeploys(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "pr-env":
		return runAppsPREnv(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "tag":
		return runAppsTag(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "untag":
		return runAppsUntag(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "log-files":
		return runAppsLogFiles(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "container-files":
		return runAppsContainerFiles(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "files":
		return runAppsFiles(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "alert-history":
		return runAppsAlertHistory(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "buckets":
		return runAppsBuckets(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "badge":
		return runAppsBadge(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "broker":
		return runAppsBroker(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "agent-safe":
		return runAppsAgentSafe(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "egress":
		return runAppsEgress(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "kafka":
		return runAppsKafka(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "health":
		return runAppsHealth(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "container-changes":
		return runAppsContainerChanges(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "instances":
		return runAppsInstances(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "containers":
		return runAppsContainers(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "networks":
		return runAppsNetworks(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "self-heal":
		return runAppsSelfHeal(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "probes":
		return runAppsProbes(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "health-score":
		return runAppsHealthScore(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "skew":
		return runAppsSkew(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "update":
		return runAppsUpdate(prog, args[1:], stdout, stderr, lookupEnv)
	case "next-cache":
		return runAppsNextCache(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "next-image-cache":
		return runAppsNextImageCache(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "compose-service":
		return runAppsComposeService(prog, args[1:], stdout, stderr, lookupEnv)
	case "vitals":
		if len(args) > 1 && args[1] == "rotate-key" {
			return runAppsVitalsRotateKey(prog, args[2:], stdout, stderr, lookupEnv)
		}
		return runAppsVitals(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "unsaved":
		return runAppsUnsaved(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "volumes":
		return runAppsVolumes(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "shares":
		return runAppsShares(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	case "restore-proof":
		return runAppsRestoreProof(prog, args[1:], stdout, stderr, lookupEnv)
	case "change-guard":
		return runAppsChangeGuard(prog, args[1:], stdout, stderr, lookupEnv)
	case "since-healthy":
		return runAppsSinceHealthy(prog, args[1:], stdout, stderr, lookupEnv)
	case "integrations":
		return runAppsIntegrations(prog, args[1:], stdout, stderr, lookupEnv) //nolint:gosec // same guard as above
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps subcommand %q\n", prog, args[0]) //nolint:gosec // same guard as above
		return exitUsage
	}
}

func appsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps create [flags]         create an app (existing image, git build, --file, or --interactive)
  %[1]s apps list [flags]             list apps
  %[1]s apps quiet [--days N]         apps with no deploy and no traffic lately
  %[1]s apps get <name> [flags]       show one app
  %[1]s apps drill <app> [flags]      restore the newest backup of every volume and database into a scratch copy and check it
  %[1]s apps validate-spec <app> --file PATH|- [flags]   check an app.yaml on the server without deploying
  %[1]s apps addresses [<app>] [--check] [--fix] [--yes]   find and fix wrong addresses between apps
  %[1]s apps listening-ports <app> [flags]   show which ports the running container listens on
  %[1]s apps next-advisor <app> [flags]   check a Next.js app's saved config and list what to fix
  %[1]s apps restore-proof <app> [flags]   when each volume and database backup was last proven to restore
  %[1]s apps change-guard <app> [flags]   whether the last config change broke the app
  %[1]s apps since-healthy <app> [flags]   what changed since the app was last healthy
  %[1]s apps skew <name> [flags]      show skew protection and the held previous release
  %[1]s apps expiry <name> [--at TIME|--in DUR|--clear]   stop an app at a date, delete it after a grace period
  %[1]s apps instances restart <name> <id> [flags]   restart one instance of an app, leaving the others running
  %[1]s apps audit                                 host ports in use plus apps missing limits, probes or a pinned tag
  %[1]s apps start-order                           boot order of every app and database as ordered stages
  %[1]s apps start-after <name> [--set REFS|--clear]   start this app only after other apps or databases
  %[1]s apps identity <name> [show|enable --audience AUD|disable]   give a running app signed identity tokens for cloud trust
  %[1]s apps helpers <name> [--add|--remove init|sidecar --name N]   init steps and sidecars
  %[1]s apps inbox list|create|delete|test|deliveries|show|replay <name> ...   receive signed webhooks and replay them
  %[1]s apps devices <name> [--grant|--revoke PATH]   give an app a USB, video or GPU device (admin)
  %[1]s apps restart-history <name>     when the container restarted, exit code, out of memory
  %[1]s apps restart-schedule <name> [--schedule EXPR|--clear]   restart an app on a cron or interval schedule
  %[1]s apps office-hours <name> [--stop EXPR --start EXPR|--clear]   stop an app on one schedule and start it on another
  %[1]s apps incident <name> [--from 6h|TIME] [--to TIME]   alerts, deploys and node changes in one window, oldest first
  %[1]s apps links list|add|remove <name> ...   keep https links (runbook, dashboard) with an app
  %[1]s apps maintenance show|set|clear <app> [flags]   maintenance page on every domain of the app, all or none
  %[1]s apps deploy <name> [flags]   deploy an image to an existing app
  %[1]s apps ci token|trust <name> [flags]   deploy from any CI with OIDC: mint a deploy token, manage which pipelines are trusted
  %[1]s apps github-actions get|set|start|finish <name> [flags]   what the GitHub Actions deploy action reports back (deployment, check run)
  %[1]s apps wait <name> [flags]        poll until a deploy attempt actually converges, exit accordingly (a CI gate for "apps deploy")
  %[1]s apps pin|unpin <name> [flags]   keep an app at the top of your list
  %[1]s apps deploy-compose <name> --file compose.yaml [flags]   deploy a Docker Compose file as an app
  %[1]s apps from-run [TEXT|--file F|-] [--create [--yes]] [flags]   preview a docker run line or compose snippet as a plan, optionally create the app
  %[1]s apps init [--file app.yaml] [flags]   write a starter app.yaml from the embedded schema, offline
  %[1]s apps detect [path] [--json]            detect language, framework, build, port offline
  %[1]s apps validate --file <app.yaml|compose.yaml> [flags]   locally parse and validate a spec file, no API call
  %[1]s apps deploy-spec <name> --file app.yaml --repo-url <url> --ref <ref> [flags]   fan an app.yaml's services: map out into N independent builds under one app
  %[1]s apps group <name> [flags]   show name's sibling services under the same multi-service app
  %[1]s apps processes <name> [flags]   show, scale and retry web, worker and release processes
  %[1]s apps hook-runs <name> [flags]   show the most recent outcome of name's pre/post-deploy hooks
  %[1]s apps sbom-diff <name> [--from ID --to ID | --against APP] [--json]   packages and licenses a release brings in
  %[1]s apps vuln-fix <name> [--package P] [--deployment ID] [--json]   raise a vulnerable dependency by pull request
  %[1]s apps test-gate <name> [--apply store|pull_request|gate] [--gate] [--json]   run the tests before deploys
  %[1]s apps load-check <name> [--status|--cancel]             short capped capacity check of its own domain
  %[1]s apps queues <name> [QUEUE] [--failed] [--watch]   job queues in the linked Redis databases
  %[1]s apps queues history <name> <database> <queue> [--window D]   depth and age of one queue over time
  %[1]s apps api-collection <name> [--deploy ID] [--out FILE]   the app's own API as a request collection, no tokens
  %[1]s apps dockerfile [path] [--print]                        write a starter Dockerfile, never overwrites
  %[1]s apps api-changes <name> [--from ID] [--to ID] [--capture]   API document changes between deploys
  %[1]s apps rollback <name> [flags]   redeploy an older image (same endpoint as deploy)
  %[1]s apps freeze set|show|clear <name> [flags]   deploy freeze windows: hold automatic deploys on a cron schedule
  %[1]s apps lock|unlock <name> [flags]             pin the live release; new builds finish but wait, held
  %[1]s apps publish <name> <deploy-id> [flags]     make one held build live
  %[1]s apps schedule set|get|history <name> [flags]   recurring redeploy of a branch's latest commit on a cron schedule
  %[1]s apps cancel-superseded enable|disable|status <name> [flags]   let a newer queued deploy replace older queued ones of the same branch
  %[1]s apps autoscale list|show|set|clear|history [name] [flags]   scale replicas on CPU, memory or request load within a minimum and maximum
  %[1]s apps auto-rollback enable|disable|status <name> [flags]   opt an app into (or out of) automatic rollback when a crashloop alert fires
  %[1]s apps watch get|set|stop <name> [flags]   post-deploy watch: mode (off, notify, auto), window, thresholds, current state
  %[1]s apps tracking <verb> [flags]                       connect Sentry, GlitchTip, PostHog or Grafana, attach apps, see new errors per deploy
  %[1]s apps smoke get|set|off|run|result <name> [flags]   paths every new release must answer, with an alert or a rollback when one does not
  %[1]s apps deploy-safety show|set|targets <name> [flags]   readiness gate, drain and post-deploy watch thresholds, and pinned rollback targets
  %[1]s apps rollback-targets <name> [flags]                 pinned releases and whether each rollback image is protected, unprotected or gone
  %[1]s apps sleep enable|disable|status|wake|now|history|wake-ahead <name> [flags]   stop an idle app and wake it on the next request
  %[1]s apps reclaim-limit apply|revert <name> [flags]   lower an idle app's memory limit from the reclaimable report, or restore it
  %[1]s apps sleep list [flags]       apps with sleep on, which are asleep, and the memory freed
  %[1]s apps urls <name> [flags]   where the app can be reached now: ports, local and LAN addresses, domains, internal DNS name
  %[1]s apps game-status <name> [flags]   game server online state, players, latency and the address players join
  %[1]s apps login-gate get|enable|disable <name> [flags]   require sign-in on every domain of an app
  %[1]s apps status-page <name> [--enable|--disable] [--title T] [flags]   publish an app on the public status page
  %[1]s apps guest-link list|create|revoke <name> [flags]    invite someone to one signed-in app
  %[1]s apps cdn get|set|resync <name> [flags]    per app Cloudflare proxy setting, with a safe re-sync of existing DNS records
  %[1]s apps abuse get|set|dry-run <name> [flags]   per app rate limit and deny lists, log_only first, with a replay of recent traffic
  %[1]s apps access <name> [--slow-ms N] [--min-status N] [flags]   recent edge requests with request and trace ids
  %[1]s apps access <name> who|public|local|only|login [--address CIDR] [--open-path P] [--preview] [flags]   who can reach the app, and presets that change it
  %[1]s apps auto-host <name> [--on|--off]   show or stop the automatic hostname and its certificate (saves certificate budget)
  %[1]s apps runtime show|set <name>         container options (tmpfs, ulimits, init, stop timeout, hosts, dns, sysctls, pids)
  %[1]s apps stops [name] | stops fix <name>|--all   apps that are killed when stopped, why, and a measured fix
  %[1]s apps visitors <name> [--domain D] [--window 1h|24h|7d|30d]   privacy-safe visitors, requests, status classes, top pages and referrers
  %[1]s apps traces list|get <name> [flags]   OTLP traces received for an app: list, or one trace as a tree
  %[1]s apps log-pipeline get|set|clear|preview <name> [flags]   redact, parse, drop or join log lines before they are stored
  %[1]s apps log-budget get|set|clear <name> [flags]   cap the log bytes kept for an app, oldest lines trimmed first
  %[1]s apps tracing enable|status|disable <name> [flags]   the app's OTLP ingest key and the env to set
  %[1]s apps errors list|issues|get|resolve|ignore|reopen <name> [fingerprint] [flags]   Sentry-compatible error issues grouped per app
  %[1]s apps errors sourcemaps upload|list|delete <name> [flags]   source maps that make browser stacks readable
  %[1]s apps error-tracking enable|status|disable <name> [flags]   the app's Sentry DSN to set as SENTRY_DSN
  %[1]s apps candidate create|list|promote|discard <name> [flags]   try a new version on a private address, then make it live
  %[1]s apps canary start|status|weight|promote|abort <name> [flags]   send a share of traffic to a new image before promoting it
  %[1]s apps split start|status|weights|promote|stop <name> [flags]   split testing: send a share of visitors to a branch deploy or release, sticky per visitor
  %[1]s apps build-hooks list|create|allow|rotate|revoke <name> [flags]   secret URLs that build and deploy the app when POSTed to
  %[1]s apps git-sources                                              every app deployed from git, with repo and branch
  %[1]s apps access-search <name> [flags]                             search one app's recent request log
  %[1]s apps auto-update enable|disable|status|check <name> [flags]   redeploy automatically when the image tag moves to a new digest
  %[1]s apps upgrade-plan <name> [flags]   show what a template upgrade would change (read-only)
  %[1]s apps upgrade <name> --yes [flags]   apply a template upgrade, watch it and roll back on failure
  %[1]s apps template-upgrade fleet|bulk [flags]   list upgradable template apps, dry run then apply a low risk bulk upgrade with a confirm token
  %[1]s apps settings predeploy-snapshot <name> [--mode off|on|require]   snapshot linked databases before each deploy; "apps rollback <name> --with-data" restores them
  %[1]s apps restore <name> [flags]                              bring a deleted app back, stopped, within the undo window
  %[1]s apps purge <name> --confirm <name> [flags]               end a deleted app's undo window now and free its name
  %[1]s apps recently-deleted list|restore [kind name] [flags]   restore a deleted app or database within the undo window
  %[1]s apps auto-rollback-slo-burn set|status <name> [mode] [flags]   how an app reacts when an SLO burn-rate alert fires: off, auto, dry_run, pause_for_human
  %[1]s apps inspect <app> <view> [flags]                         read-only diagnostics: effective-config, pending-changes, failure-context, rollback-targets, image-status
  %[1]s apps attestation <name> [--build ID] [--verify] [--json]   signed build attestation, verified against the instance key and image digest
  %[1]s apps deploys list <name> [flags]                          real, row-per-attempt deploy history, newest first
  %[1]s apps deploys compare <name> --from ID [--to ID] [flags]   diff two deploy attempts, or one against the current live state
  %[1]s apps deploys slow-routes <name> [deploy-id]   routes slower after a deploy
  %[1]s apps deploys page-check <name> [deploy-id] [--run]   http links and page weight of the start page
  %[1]s apps visual-compare <name> --from ID [--to ID] [flags]   compare the pictures of two deploys
  %[1]s apps promote <name> --to ENVIRONMENT_ID [--target NAME] [--preview] [flags]   promote name's image onto a sibling app in another environment
  %[1]s apps restart <name> [flags]     recreate the running container, no image change
  %[1]s apps summary [flags]                       fleet status counts: running, failing, deploying, stopped
  %[1]s apps changes <name> [--window 1h] [flags]  recent deploy, config and env changes with the likely cause flagged, plus config revisions
  %[1]s apps revert <name> [--to N] [--yes] [flags]  put env, scale, resources, domains and health back to a revision (data and volumes untouched)
  %[1]s apps at <name> --time T [flags]  the app as it was at a time (revision, deploy, env key names, domains, scale)
  %[1]s apps diff <name> --from T1 [--to T2] [flags]  what changed between two times
  %[1]s apps revert-to <name> --time T [--apply] [flags]  plan, or apply, a return to the config at a time
  %[1]s apps timeline <name> [--limit N] [flags]   what happened to an app: deploys, restarts, env, secret and config changes
  %[1]s apps apply <name> [flags]       restart an app so saved env, secret and config changes take effect
  %[1]s apps pending-changes [flags]    list every app that waits for a restart to use saved changes
  %[1]s apps domains list|add|remove <name> [domain...] [flags]   show or change an app's domains
  %[1]s apps streams list <name> [flags]                                                    list an app's raw TCP port forwards
  %[1]s apps streams create <name> --host-port N --container-port N [--protocol tcp] [flags]   forward a host port to one container port
  %[1]s apps streams delete <name> <id> [flags]                                              remove a stream
  %[1]s apps stop <name> [flags]        stop an app's running container
  %[1]s apps keep <name> [flags]        keep a one-click trial deployment as a permanent app
  %[1]s apps start <name> [flags]       start an app previously stopped
  %[1]s apps scale <name> --replicas N [--strategy S] [flags]   change replica count and/or deploy strategy
  %[1]s apps scale <name> web=2 worker=1 [flags]   set replicas per service
  %[1]s apps delete <name> [flags]      remove an app and stop its containers
  %[1]s apps tree <name> [flags]     show what an app consists of as a tree (--watch to redraw)
  %[1]s apps open <name> [--print]   open the app's public URL in your browser
  %[1]s apps status <name> [flags]   show an app's current reconcile conditions
  %[1]s apps diagnose <name> [--deploy ID] [--fix [--yes] [--timeout D]] [--apply-fix N] [--input FIELD=VALUE] [flags]   explain a failed deploy or crashloop, optionally fix it
  %[1]s apps repair <name> [--session ID] [--approve N] [flags]   propose and apply a fix for a failed deploy
  %[1]s apps preflight <name> [--require-env A,B] [flags]   run pre-deploy checks (DNS, ports, disk, image, env)
  %[1]s apps resource-recommendation <name> [flags]   suggest memory/CPU limits from historical usage
  %[1]s apps cost <name> [flags]   estimate what this app's CPU/memory would cost under reference providers (not a real bill)
  %[1]s apps network <name> [flags]   show the live traffic path: container port, host port, running
  %[1]s apps aliases <name> [--set a,b | --clear]   extra DNS names for this app on shared private networks
  %[1]s apps exposure <name> [--mode proxied|direct] [--host-port N] [--port N] [--preview] [check]   change container port or direct host-port exposure, probe reachability
  %[1]s apps export <name> [--format compose] [--out DIR|-]   write the app as plain docker-compose.yml, .env.example and README.md (no secret values)
  %[1]s apps logs <name> [flags]     search an app's stored log entries, or --follow to stream live
  %[1]s apps metrics <name> --metric NAME [flags]   query an app's metric time series
  %[1]s apps requests <name> [flags]                show request rate, errors and latency from the ingress
  %[1]s apps requests start|stop|list|show|replay <name>   capture, inspect and replay single requests
  %[1]s apps requests forward <name> --to localhost:PORT   send captured requests on to this machine
  %[1]s apps resource-usage [flags]   rank every app by latest CPU/memory/network usage
  %[1]s apps find-bad-release <name> [flags]     name the release where the app first got worse
  %[1]s apps overview [name ...] [flags]   CPU, memory, traffic and errors for every app in one request
  %[1]s apps exec <name> --<cmd> [args...]   run a command in the app's container, exits with its real exit code
  %[1]s apps run <name> [--service S] -- <cmd> [args...]   run a command once in a fresh container, exits with its exit code
  %[1]s apps rehearse <name> [--image REF] [--database DB]   run the migration on a copy of the database and exit non-zero when it fails
  %[1]s apps rehearse <name> --from-backup [--database DB]   restore the newest backup with no network and exit non-zero when it fails
  %[1]s apps rehearse <name> --from-backup --boot            also migrate it, start the release against it and check health
  %[1]s apps debug <name> [--deploy ID] [--ttl 30m]   open a shell in a copy of an app that will not start
  %[1]s apps console <name> [-- command...]   open the console its template declares (for example rcon-cli)
  %[1]s apps tunnel <name> [--service s] [--port p] [--local-port n]   reach a private app port from 127.0.0.1
  %[1]s apps exec-access enable|disable|status <name> [flags]   opt an app into (or out of) shell/exec access, on by default
  %[1]s apps log-drain get|set|clear <name> [flags]   configure an external log drain
  %[1]s apps scheduled-tasks <verb> [flags]   manage cron-scheduled commands run inside the app's container
  %[1]s apps base-image <show|check|rebuild|auto-rebuild> <app>   rebuild when a base image changed, by hand or on its own
  %[1]s apps predeploy-suggest <app> [--apply]                  migration command the repository calls for
  %[1]s apps import-repos --repo <url#branch> ... [--apply]     one app per repository, planned first
  %[1]s apps allow-host <app> [--apply]                         allow a domain the app refuses
  %[1]s apps sbom <app> [deploy-id] [--download]   show a deploy's software bill of materials
  %[1]s apps scan <verb> <app> [flags]    enable/disable/status/run/gate/override vulnerability scanning
  %[1]s apps cache <show|clear> <name>    show or clear one app's BuildKit build cache on the builder
  %[1]s apps backups restore <app> <service> <run> [--yes] [--wait]   restore a compose database service from a backup run
  %[1]s apps build-cache <verb> [flags]   show/set/clear/remove the BuildKit remote cache on a storage destination
  %[1]s apps build-settings <verb> [flags]  show/set builder, Dockerfile path, target stage, no-cache and provider
  %[1]s apps build-stats <name> [--limit N]   build duration trend (p50, p95) and cache hits
  %[1]s apps build-speed <name> [--fix]   time saved by build cache and speedup suggestions
  %[1]s apps build-limits <verb> [flags]   show/set/reset the build timeout and concurrency limit
  %[1]s apps alerts <verb> [flags]   manage alert rules (threshold, crashloop, cert_expiry)
  %[1]s apps deploy-notify-targets <verb> [flags]   manage which notification channels get a deploy's outcome
  %[1]s apps organizations <verb> [flags]   manage organizations, which group projects
  %[1]s apps projects <verb> [flags]   manage projects, which group apps and databases
  %[1]s apps environments <verb> [flags]   manage a project's environments (staging, production, ...)
  %[1]s apps set-environment <name> <environment-id> [flags]   tag an app with an environment
  %[1]s apps move-env <name> <environment-id> [--confirm] [flags]   move an app to another environment (protected ones need approval)
  %[1]s apps clear-environment <name> [flags]   remove an app's environment tag
  %[1]s apps set-project <name> <project-id> [flags]   move an app into a project
  %[1]s apps clear-project <name> [flags]   remove an app's project assignment
  %[1]s apps placement <name> [--database] [flags]   explain why an app runs on its node and what each node offered
  %[1]s apps set <name> --pr-comment-commands on|off [flags]   turn pull request comment commands on or off
  %[1]s apps set-node <name> <node-id> [--with-volumes] [flags]   move an app to another node, optionally taking its named volumes with it
  %[1]s apps clear-node <name> [--with-volumes] [flags]   move an app back to this control plane's own local node
  %[1]s apps previews <verb> [flags]   manage preview environments per pull request
  %[1]s apps preview-policy <verb> <app> [flags]   reveal or rotate the generated preview password
  %[1]s apps secrets <verb> [flags]   manage an app's encrypted secret values
  %[1]s apps chart-notes <list|add|delete> <name>   your own notes on an app's charts
  %[1]s apps terminal-recordings <list|show|list-all|delete>   replay recorded terminal sessions
  %[1]s apps env <verb> [flags]   import a .env file into, or export (secret-free) from, an app's plain env vars
  %[1]s apps analyze <repo-url> [flags]  explain what is detected in a repo, creates nothing
  %[1]s apps git-source <verb> [flags]   connect a repo for auto-deploy-on-push
  %[1]s apps webhook-deliveries <verb> [flags]   inspect and replay recent inbound git webhook requests
  %[1]s apps copy-settings <from> --to a,b [--yes]   copy rollout and rollback settings to other apps, preview first
  %[1]s apps clone <name> <new-name> [flags]   duplicate an app's desired state under a new name
  %[1]s apps save-as-template <name> [flags]   save an app's current desired state as a reusable one-click template
  %[1]s apps images <name> [flags]   list locally-present image tags under an app's current image repo
  %[1]s apps storage <verb> [flags]   attach/detach a connected bucket as this app's object storage
  %[1]s apps database <verb> [flags]   attach/detach a managed database as this app's connection-env-var source
  %[1]s apps connect <app> <database> [--field FIELD] [--env-var NAME] [flags]   connect <app> to a managed database (multiple connections allowed, unlike "apps database")
  %[1]s apps disconnect <app> <env-var> [flags]                                  remove one connection by its env var name
  %[1]s apps connections list|suggest <app> [flags]                              list current connections, or managed databases <app> could connect to
  %[1]s apps models list|attach|detach <app> [model] [flags]                     give <app> a deployed model's address, name and own key
  %[1]s apps email show|attach|detach|test <app> [provider-id] [flags]           give <app> SMTP_* settings from a sending provider
  %[1]s apps builds trigger <name> --repo URL --ref REF [flags]   build and deploy an image from a git source
  %[1]s apps moves <verb> [flags]      inspect "apps set-node --with-volumes" move-with-volumes history
  %[1]s apps vault-env <verb> [flags]   declare/remove an env var resolved live from an external Vault instance
  %[1]s apps preview-env <verb> [flags]   declare/remove a preview-specific env var override, applied only when a preview is created
  %[1]s apps branch-env <verb> [flags]    declare/remove a branch-scoped env var override, applied only when a preview's own branch matches
  %[1]s apps commands <verb> <app>          saved commands: list, add, rm, run, runs
  %[1]s apps agent-context <name> [flags]   print what a coding agent needs for this app, without secret values
  %[1]s apps contexts <verb> [flags]      set env and build overrides per deploy context, show the effective config
  %[1]s apps branch-deploys <verb> [flags]   choose which branches get a stable per-branch deploy, list and remove them
  %[1]s apps pr-env <verb> [flags]        declare/remove an env var override for one pull request's preview
  %[1]s apps tag <name> <tag> [flags]     attach a tag (by name) to an app, creating it first if new
  %[1]s apps untag <name> <tag> [flags]   detach a tag (by name) from an app
  %[1]s apps files <ls|set|rm> <name> [flags]   manage an app's inline config files
  %[1]s apps container-files <name> | put|mkdir|rm <name> <path>   list and change files in the running container
  %[1]s apps log-files <name> [--path <file>] [--follow]          read log files inside the running container
  %[1]s apps alert-history|buckets|badge <name> [flags]   read the app's alert history, bound buckets or badge settings
  %[1]s apps broker <verb> [flags]        list/set/remove an app's credential broker routes
  %[1]s apps egress <verb> [flags]        get/set/clear an app's outbound network allowlist
  %[1]s apps agent-safe <name> [flags]    allowlist plus credential broker for an AI agent, in one step
  %[1]s apps kafka <name> [flags]         topics and consumer group lag of a Kafka cluster app
  %[1]s apps health <verb> [flags]        get/set/clear an app's readiness and liveness probes
  %[1]s apps containers <name> [flags]    per replica container: state, image, ports, usage
  %[1]s apps networks <name> [flags]      compose networks: subnet, aliases, address, why blocked
  %[1]s apps container-changes <name> [flags]  files changed inside the running containers, suspicious ones flagged
  %[1]s apps unsaved [app] [flags]             files that only live in a container and that the next deploy deletes; keep them with apps unsaved keep
  %[1]s apps auto-promote <app> [on|off|status]  promote to the next environment after a soak
  %[1]s apps self-heal <name> [on|off|inherit]  show or set automatic repair for an app
  %[1]s apps probes <name> [flags]        recent liveness and startup probe results
  %[1]s apps health-score <name> [flags]  pass/warn/fail readiness verdict: deploy, security, resilience, observability
  %[1]s apps vitals <name> [flags]        p75 web vitals (LCP, INP, CLS, TTFB, FCP) overall and per route
  %[1]s apps volumes <verb> [flags]       get/attach/detach a named Docker volume outside a redeploy
  %[1]s apps shares <verb> [flags]        list/attach/detach/check NFS or SMB network shares

Run "%[1]s apps <subcommand> -h" for a subcommand's own flags.
`, prog)
}
