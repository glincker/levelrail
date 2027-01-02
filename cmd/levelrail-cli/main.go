// Command levelrail-cli is a scriptable HTTP client for the control plane's /api/v1 API.
// Every required input has a flag, so CI or an agent with no TTY never hangs on a prompt.
// With --json, stdout is a single JSON value; diagnostics always go to stderr.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
)

func main() {
	// tag: 844c7b68b707
	prog := normalizeProg(os.Args[0])
	useCommandName(prog)
	// Piped stdin or stdout implies CI mode; run() only sees env so tests stay deterministic.
	forceCI = !isTerminal(os.Stdin) || !isTerminal(os.Stdout)
	restoreConsole := enableConsoleANSI(os.Stdout, os.Stderr)
	// The hint is for a person, so a redirected stderr never gets it.
	finishHint := func() {}
	if isTerminal(os.Stderr) {
		finishHint = startUpdateHint(prog, os.Args[1:], os.Stderr, os.LookupEnv)
	}
	args, noPager := extractNoPagerFlag(os.Args[1:])
	out, stopPager := startPager(prog, args, noPager, os.Stdout, os.LookupEnv)
	code := run(prog, args, out, os.Stderr, os.LookupEnv)
	stopPager()
	finishHint()
	if code == exitOK {
		maybeSkewWarn(prog, os.Args[1:], os.Stderr, isTerminal(os.Stderr), os.LookupEnv, time.Now)
		maybeAutoUpdate(prog, os.Args[1:], os.Stderr, os.LookupEnv)
	}
	restoreConsole()
	os.Exit(code)
}

// run returns an int exit code instead of calling os.Exit, so tests can drive dispatch directly.
func run(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cliProg = prog
	// A later run in the same process must not inherit JSON errors.
	defer func() { errorsAsJSON = false }()
	hw := &hintWriter{dst: stderr}
	// JSON callers parse stdout, so a usage error that only wrote to stderr still owes them an object.
	var sent *usageCapture
	var head *usageCapture
	out := stdout
	if wantsJSONOutput(args) {
		sent, head = &usageCapture{dst: stdout}, &usageCapture{dst: stderr}
		out, hw.dst = sent, head
	}
	code := runDispatch(prog, args, out, hw, lookupEnv)
	if code != exitOK {
		if bad, hint := hw.flagHint(prog, args); bad != "" {
			why, next := splitHintLines(hint)
			st := errorStyler(stderr, errorsAsJSON)
			_, _ = fmt.Fprint(stderr, errorHeadLine(st, "unknown flag --"+bad)+errorTailLines(st, why, next))
		} else if v := valueHint(prog, args, hw.text(), lookupEnv, time.Now()); v != "" {
			_, _ = fmt.Fprint(stderr, v)
		}
	}
	if code == exitUsage && sent != nil && sent.wrote == 0 {
		writeUsageJSON(stdout, prog, args, head.first())
	}
	return code
}

const errCodeUsage = "usage"

// usageCapture passes writes through, counting them and keeping the start of the stream.
type usageCapture struct {
	dst   io.Writer
	wrote int
	start []byte
}

func (c *usageCapture) Write(p []byte) (int, error) {
	c.wrote += len(p)
	if room := 512 - len(c.start); room > 0 {
		c.start = append(c.start, p[:min(room, len(p))]...)
	}
	return c.dst.Write(p)
}

// first is the first line that says what went wrong, not a usage heading.
func (c *usageCapture) first() string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(c.start)), "\n")
	if line == "" || strings.HasPrefix(line, "Usage") {
		return "missing or unknown command or argument"
	}
	return line
}

func writeUsageJSON(w io.Writer, prog string, args []string, msg string) {
	path, _, _ := helpPath(args)
	next := strings.Join(append(append([]string{prog}, path...), "--help"), " ")
	_ = writeJSONValue(w, jsonError{Error: msg, Code: errCodeUsage, ExitCode: exitUsage, Next: []string{next}})
}

func runDispatch(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	rawLookupEnv = lookupEnv
	lookupEnv = currentContextLookup(prog, envAliasLookup(lookupEnv))
	// Hidden verb behind shell Tab completion; handled before any trust or hint machinery so it stays quiet and fast.
	if len(args) > 0 && args[0] == "__complete" {
		return runHiddenComplete(prog, args[1:], stdout, lookupEnv)
	}
	ciMode = forceCI || ciEnv(rawLookupEnv)
	if colorDisabled(rawLookupEnv, ciMode) {
		_ = os.Setenv(envNoColor, "1")
	}
	versionFromFlag = len(args) > 0 && (args[0] == "--version" || args[0] == "-v")
	if versionFromFlag {
		args = append([]string{"version"}, args[1:]...)
	}
	args, debug := extractDebugFlag(args)
	args, noColorFlag = extractNoColorFlag(args)
	args, themeFlag = extractThemeFlag(args)
	args, insecureHTTP := extractInsecureHTTPFlag(args)
	var noInput bool
	args, noInput = extractNoInputFlag(args)
	ciMode = ciMode || noInput
	args, contextConfirmFlag = extractContextConfirmFlag(args)
	var reqErr error
	args, reqErr = extractRequestBoundFlags(args, rawLookupEnv)
	if reqErr != nil {
		_, _ = fmt.Fprintln(stderr, reqErr)
		return exitUsage
	}
	// Always set so a previous run() in this process never leaks the opt-in.
	apiclient.SetInsecureHTTP(insecureHTTP)
	args, scopeFlags = extractScopeFlags(expandTemplateFlag(expandOutputShorthand(args)))
	// --output json must shape errors like --json does.
	errorsAsJSON = wantsJSONOutput(args)
	// Reset every run so a saved setting never leaks between calls in one process.
	defaultOutput = readSetting(prog, settingOutput)
	resolveActiveTheme(prog, stderr, rawLookupEnv)
	installServerTrust(prog, args, stderr, lookupEnv)
	apiclient.ResetServerPins()
	if debug {
		apiclient.SetDebugTrace(stderr)
	} else {
		// Always set, never left as whatever a previous run() call in
		// this process left behind (a test binary calls run() many
		// times, e.g. completion_test.go's dispatch table).
		apiclient.SetDebugTrace(nil)
	}

	// Only a person at a terminal gets the overview; scripts keep the usage text and exit code.
	if len(args) == 0 && !ciMode && homeIsTerminal(stdout) {
		return runHome(prog, stdout, stderr, lookupEnv)
	}
	if len(args) == 0 {
		printLogo(stderr, lookupEnv, clistyle.LogoState{Context: clistyle.CtxHelp})
		writeSimpleHelp(prog, stderr, lookupEnv)
		return exitUsage
	}

	args = expandVerbAliases(expandUserAlias(prog, args))
	lookupEnv = localProfileLookup(prog, args, lookupEnv)
	syncServerBetaFeatures(prog, args, lookupEnv)
	if rejectDisabledExperimental(prog, args, stderr) {
		return exitUsage
	}

	if err := guardProtectedContext(prog, args, contextConfirmFlag, lookupEnv, stdinSource, stderr); err != nil {
		return reportError(stdout, stderr, errorsAsJSON, err)
	}

	if hasParityExtra(args[0], args) {
		return runParityExtra(prog, args[0], args, stdout, stderr, lookupEnv)
	}

	switch args[0] {
	case "-h", "--help":
		printLogo(stdout, lookupEnv, clistyle.LogoState{Context: clistyle.CtxHelp})
		writeSimpleHelp(prog, stdout, lookupEnv)
		return exitOK
	case "help":
		if len(args) == 2 && args[1] == "topics" {
			_, _ = fmt.Fprint(stdout, helpTopicList(prog))
		} else if len(args) == 2 && printHelpTopic(prog, args[1], stdout, lookupEnv) {
			return exitOK
		} else if len(args) > 1 && (args[1] == "advanced" || args[1] == "all") {
			_, _ = fmt.Fprint(stdout, rootUsage(prog))
		} else if len(args) > 1 && isKnownVerb(args[1]) {
			// Verbs may print their help to stderr, so both land on stdout for help <verb>.
			code := runDispatch(prog, append([]string{args[1], "--help"}, args[2:]...), stdout, stdout, lookupEnv)
			if code == exitUsage {
				code = exitOK
			}
			return code
		} else if len(args) > 1 {
			return runCommandSearch(prog, args[1:], stdout)
		} else {
			printLogo(stdout, lookupEnv, clistyle.LogoState{Context: clistyle.CtxHelp})
			writeSimpleHelp(prog, stdout, lookupEnv)
		}
		return exitOK
	case "link":
		return runLink(prog, args[1:], stdout, stderr, lookupEnv)
	case "commands":
		if len(args) > 1 && errorsAsJSON && strings.HasPrefix(args[1], "-") && args[1] != "-h" && args[1] != "--help" {
			return runCommandsList(prog, stdout, stderr)
		}
		return runCommands(prog, args[1:], stdout, stderr, lookupEnv)
	case "up":
		return runUp(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "dev":
		return runDev(prog, args[1:], stdout, stderr, lookupEnv)
	case "start":
		return runStart(prog, args[1:], stdout, stderr, lookupEnv)
	case "next":
		return runNext(prog, args[1:], stdout, stderr, lookupEnv)
	case "vm":
		return runVM(prog, args[1:], stdout, stderr, lookupEnv)
	case "ports":
		return runPorts(prog, args[1:], stdout, stderr, lookupEnv)
	case "bundle":
		return runBundle(prog, args[1:], stdout, stderr, lookupEnv)
	case "uninstall":
		return runUninstall(prog, args[1:], stdout, stderr, lookupEnv)
	case "launchd":
		return runLaunchd(prog, args[1:], stdout, stderr, lookupEnv)
	case "builders":
		return runBuilders(prog, args[1:], stdout, stderr, lookupEnv)
	case "builder":
		return runBuilder(prog, args[1:], stdout, stderr, lookupEnv)
	case "open":
		return runOpen(prog, args[1:], stdout, stderr, lookupEnv)
	case "login":
		return runLogin(prog, args[1:], stdout, stderr, lookupEnv)
	case "connect":
		return runConnectServer(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "backup":
		return runBackupAlias(prog, args[1:], stdout, stderr, lookupEnv)
	case "restore":
		return runRestoreAlias(prog, args[1:], stdout, stderr, lookupEnv)
	case "errors":
		return runFleetErrors(prog, args[1:], stdout, stderr, lookupEnv)
	case "incidents":
		return runIncidents(prog, args[1:], stdout, stderr, lookupEnv)
	case "analysis":
		return runAnalysis(prog, args[1:], stdout, stderr, lookupEnv)
	case "delivery-failures":
		return runDeliveryFailures(prog, args[1:], stdout, stderr, lookupEnv)
	case "delivery-metrics":
		return runDeliveryMetrics(prog, args[1:], stdout, stderr, lookupEnv)
	case "announcements":
		return runAnnouncements(prog, args[1:], stdout, stderr, lookupEnv)
	case "apps":
		return runApps(prog, args[1:], stdout, stderr, lookupEnv)
	case "projects":
		return runAppsProjects(prog, args[1:], stdout, stderr, lookupEnv)
	case "git":
		return runGit(prog, args[1:], stdout, stderr, lookupEnv)
	case "previews":
		return runAppsPreviews(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy":
		return runAliasedDeploy(prog, args[1:], stdout, stderr, lookupEnv)
	case "rollback":
		return runAliasedRollback(prog, args[1:], stdout, stderr, lookupEnv)
	case "restart":
		return runAppsRestart(prog, args[1:], stdout, stderr, lookupEnv)
	case "ls":
		return runAliasedLs(prog, args[1:], stdout, stderr, lookupEnv)
	case "ps":
		return runAliasedPs(prog, args[1:], stdout, stderr, lookupEnv)
	case "rm":
		return runAliasedRm(prog, args[1:], stdout, stderr, lookupEnv)
	case "alias":
		return runAlias(prog, args[1:], stdout, stderr)
	case "databases", "db":
		return runDatabases(prog, args[1:], stdout, stderr, lookupEnv)
	case "functions":
		return runFunctions(prog, args[1:], stdout, stderr, lookupEnv)
	case "jobs":
		return runJobs(prog, args[1:], stdout, stderr, lookupEnv)
	case "models":
		return runModels(prog, args[1:], stdout, stderr, lookupEnv)
	case "auth":
		return runAuth(prog, args[1:], stdout, stderr, lookupEnv)
	case "whoami":
		return runWhoami(prog, args[1:], stdout, stderr, lookupEnv)
	case "profile":
		return runProfile(prog, args[1:], stdout, stderr, lookupEnv)
	case "tokens":
		return runTokens(prog, args[1:], stdout, stderr, lookupEnv)
	case "cleanup":
		return runCleanup(prog, args[1:], stdout, stderr, lookupEnv)
	case "pairings":
		return runPairings(prog, args[1:], stdout, stderr, lookupEnv)
	case "server-links":
		return runServerLinks(prog, args[1:], stdout, stderr, lookupEnv)
	case "mobile":
		return runMobile(prog, args[1:], stdout, stderr, lookupEnv)
	case "addons":
		return runAddons(prog, args[1:], stdout, stderr, lookupEnv)
	case "plugins":
		return runPlugins(prog, args[1:], stdout, stderr, lookupEnv)
	case "mail":
		return runMail(prog, args[1:], stdout, stderr, lookupEnv)
	case "dns":
		return runDNS(prog, args[1:], stdout, stderr, lookupEnv)
	case "certs":
		return runCerts(prog, args[1:], stdout, stderr, lookupEnv)
	case "domains":
		return runDomains(prog, args[1:], stdout, stderr, lookupEnv)
	case "sleep":
		return runSleep(prog, args[1:], stdout, stderr, lookupEnv)
	case "schedules":
		return runSchedules(prog, args[1:], stdout, stderr, lookupEnv)
	case "recover":
		return runRecover(prog, args[1:], stdout, stderr, lookupEnv)
	case "backups":
		return runBackups(prog, args[1:], stdout, stderr, lookupEnv)
	case "pitr":
		return runPITR(prog, args[1:], stdout, stderr, lookupEnv)
	case "archive":
		return runArchive(prog, args[1:], stdout, stderr, lookupEnv)
	case "control-plane-backups":
		return runControlPlaneBackups(prog, args[1:], stdout, stderr, lookupEnv)
	case "control-plane":
		return runControlPlane(prog, args[1:], stdout, stderr, lookupEnv)
	case "app-volume-backups":
		return runAppVolumeBackups(prog, args[1:], stdout, stderr, lookupEnv)
	case "cloudflare-tunnel":
		return runCloudflareTunnel(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "tailscale":
		return runTailscale(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "vault":
		return runVault(prog, args[1:], stdout, stderr, lookupEnv)
	case "registry":
		return runRegistry(prog, args[1:], stdout, stderr, lookupEnv)
	case "connections":
		return runConnections(prog, args[1:], stdout, stderr, lookupEnv)
	case "channels":
		return runChannels(prog, args[1:], stdout, stderr, lookupEnv)
	case "push-subscriptions":
		return runPushSubscriptions(prog, args[1:], stdout, stderr, lookupEnv)
	case "providers":
		return runProviderAccounts(prog, args[1:], stdout, stderr, lookupEnv)
	case "cloudflare":
		return runCloudflare(prog, args[1:], stdout, stderr, lookupEnv)
	case "freeze":
		return runFreeze(prog, args[1:], stdout, stderr, lookupEnv)
	case "oncall":
		return runOnCall(prog, args[1:], stdout, stderr, lookupEnv)
	case "alerts":
		return runAlerts(prog, args[1:], stdout, stderr, lookupEnv)
	case "status-page":
		return runStatusPage(prog, args[1:], stdout, stderr, lookupEnv)
	case "mcp-clients":
		return runMCPClients(prog, args[1:], stdout, stderr, lookupEnv)
	case "monitors":
		return runMonitors(prog, args[1:], stdout, stderr, lookupEnv)
	case "time-machine":
		return runTimeMachine(prog, args[1:], stdout, stderr, lookupEnv)
	case "env":
		return runEnv(prog, args[1:], stdout, stderr, lookupEnv)
	case "commit-signing":
		return runCommitSigning(prog, args[1:], stdout, stderr, lookupEnv)
	case "shared-env":
		return runSharedEnv(prog, args[1:], stdout, stderr, lookupEnv)
	case "storage":
		return runStorage(prog, args[1:], stdout, stderr, lookupEnv)
	case "logs":
		return runLogs(prog, args[1:], stdout, stderr, lookupEnv)
	case "metrics":
		return runMetrics(prog, args[1:], stdout, stderr, lookupEnv)
	case "host-config":
		return runHostConfig(prog, args[1:], stdout, stderr, lookupEnv)
	case "device-configs":
		return runDeviceConfigs(prog, args[1:], stdout, stderr, lookupEnv)
	case "backup-targets":
		return runBackupTargets(prog, args[1:], stdout, stderr, lookupEnv)
	case "bootstrap-script":
		return runBootstrapScript(prog, args[1:], stdout, stderr, lookupEnv)
	case "registries":
		return runRegistries(prog, args[1:], stdout, stderr, lookupEnv)
	case "registry-credentials":
		return runRegistryCredentials(prog, args[1:], stdout, stderr, lookupEnv)
	case "nas":
		return runNAS(prog, args[1:], stdout, stderr, lookupEnv)
	case "external-apps":
		return runExternalApps(prog, args[1:], stdout, stderr, lookupEnv)
	case "network-devices":
		return runNetworkDevices(prog, args[1:], stdout, stderr, lookupEnv)
	case "network-shares":
		return runNetworkShares(prog, args[1:], stdout, stderr, lookupEnv)
	case "private-networks":
		return runPrivateNetworks(prog, args[1:], stdout, stderr, lookupEnv)
	case "firewall":
		return runFirewall(prog, args[1:], stdout, stderr, lookupEnv)
	case "host-actions":
		return runHostActions(prog, args[1:], stdout, stderr, lookupEnv)
	case "security":
		return runSecurity(prog, args[1:], stdout, stderr, lookupEnv)
	case "flags":
		return runFlags(prog, args[1:], stdout, stderr, lookupEnv)
	case "sandbox":
		return runSandboxHub(prog, args[1:], stdout, stderr, lookupEnv)
	case "sandboxes":
		return runSandboxes(prog, args[1:], stdout, stderr, lookupEnv)
	case "tags":
		return runTags(prog, args[1:], stdout, stderr, lookupEnv)
	case "dashboards":
		return runDashboards(prog, args[1:], stdout, stderr, lookupEnv)
	case "ci":
		return runCI(prog, args[1:], stdout, stderr, lookupEnv)
	case "pipelines":
		return runPipelines(prog, args[1:], stdout, stderr, lookupEnv)
	case "hub":
		if len(args) > 1 && (args[1] == "-h" || args[1] == "--help") {
			_, _ = fmt.Fprint(stdout, hubUsage(prog))
			return exitOK
		}
		return runHub(prog, args[1:], stdout, stderr, lookupEnv)
	case "events":
		return runEvents(prog, args[1:], stdout, stderr, lookupEnv)
	case "release-groups":
		return runReleaseGroups(prog, args[1:], stdout, stderr, lookupEnv)
	case "deployments", "deploys":
		return runDeployments(prog, args[1:], stdout, stderr, lookupEnv)
	case "traffic":
		return runTraffic(prog, args[1:], stdout, stderr, lookupEnv)
	case "images":
		return runImages(prog, args[1:], stdout, stderr, lookupEnv)
	case "builds":
		return runBuilds(prog, args[1:], stdout, stderr, lookupEnv)
	case "cache":
		return runCache(prog, args[1:], stdout, stderr, lookupEnv)
	case "forms":
		return runForms(prog, args[1:], stdout, stderr, lookupEnv)
	case "lb":
		return runLB(prog, args[1:], stdout, stderr, lookupEnv)
	case "preview":
		return runPreview(prog, args[1:], stdout, stderr, lookupEnv)
	case "apply":
		return runApply(prog, args[1:], stdout, stderr, lookupEnv)
	case "check":
		return runCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "validate":
		return runValidate(prog, args[1:], stdout, stderr, lookupEnv)
	case "drift":
		return runDrift(prog, args[1:], stdout, stderr, lookupEnv)
	case "diff":
		return runDiff(prog, args[1:], stdout, stderr, lookupEnv)
	case "inventory":
		return runInventory(prog, args[1:], stdout, stderr, lookupEnv)
	case "export":
		return runExport(prog, args[1:], stdout, stderr, lookupEnv)
	case "releases":
		return runReleases(prog, args[1:], stdout, stderr, lookupEnv)
	case "assets":
		return runAssets(prog, args[1:], stdout, stderr, lookupEnv)
	case "stack":
		return runStack(prog, args[1:], stdout, stderr, lookupEnv)
	case "compliance":
		return runCompliance(prog, args[1:], stdout, stderr, lookupEnv)
	case "observability":
		return runObservability(prog, args[1:], stdout, stderr, lookupEnv)
	case "otel":
		return runOtel(prog, args[1:], stdout, stderr, lookupEnv)
	case "event-webhooks":
		return runEventWebhooks(prog, args[1:], stdout, stderr, lookupEnv)
	case "webhooks":
		return runWebhooks(prog, args[1:], stdout, stderr, lookupEnv)
	case "cdn":
		return runCDN(prog, args[1:], stdout, stderr, lookupEnv)
	case "instance":
		return runInstance(prog, args[1:], stdout, stderr, lookupEnv)
	case "calendar":
		return runCalendar(prog, args[1:], stdout, stderr, lookupEnv)
	case "maintenance":
		return runMaintenance(prog, args[1:], stdout, stderr, lookupEnv)
	case "policy":
		return runPolicy(prog, args[1:], stdout, stderr, lookupEnv)
	case "signers":
		return runSigners(prog, args[1:], stdout, stderr, lookupEnv)
	case "app-types":
		return runAppTypes(prog, args[1:], stdout, stderr, lookupEnv)
	case "status-reasons":
		return runStatusReasons(prog, args[1:], stdout, stderr, lookupEnv)
	case "clusters":
		return runClusters(prog, args[1:], stdout, stderr, lookupEnv)
	case "service-map":
		return runServiceMap(prog, args[1:], stdout, stderr, lookupEnv)
	case "fleet":
		return runFleet(prog, args[1:], stdout, stderr, lookupEnv)
	case "nodes":
		return runNodes(prog, args[1:], stdout, stderr, lookupEnv)
	case "platform-receipt":
		return runPlatformReceipt(prog, args[1:], stdout, stderr, lookupEnv)
	case "status":
		return runStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "upgrade":
		return runUpgrade(prog, args[1:], stdout, stderr, lookupEnv)
	case "updates":
		return runUpdates(prog, args[1:], stdout, stderr, lookupEnv)
	case "readiness":
		return runReadiness(prog, args[1:], stdout, stderr, lookupEnv)
	case "version":
		return runVersion(prog, args[1:], stdout, stderr, lookupEnv)
	case "feedback":
		return runFeedback(prog, args[1:], stdout, stderr, lookupEnv)
	case "update", "self-update":
		return runUpdate(prog, args[1:], stdout, stderr, lookupEnv)
	case "changelog":
		return runChangelog(prog, args[1:], stdout, stderr, lookupEnv)
	case "ai-control":
		return runAIControl(prog, args[1:], stdout, stderr, lookupEnv)
	case "agent-activity":
		return runAgentActivity(prog, args[1:], stdout, stderr, lookupEnv)
	case "audit-log":
		return runAuditLog(prog, args[1:], stdout, stderr, lookupEnv)
	case "audit-verify":
		return runAuditVerify(prog, args[1:], stdout, stderr, lookupEnv)
	case "audit-anchor-key":
		return runAuditAnchorKey(prog, args[1:], stdout, stderr, lookupEnv)
	case "receipts":
		return runReceipts(prog, args[1:], stdout, stderr, lookupEnv)
	case "audit-purge":
		return runAuditPurge(prog, args[1:], stdout, stderr, lookupEnv)
	case "diagnose":
		return runDiagnose(prog, args[1:], stdout, stderr, lookupEnv)
	case "inbox":
		return runInbox(prog, args[1:], stdout, stderr, lookupEnv)
	case "attention":
		return runAttention(prog, args[1:], stdout, stderr, lookupEnv)
	case "tui":
		return runTUI(prog, args[1:], stdout, stderr, lookupEnv)
	case "init":
		return runInit(prog, args[1:], stdout, stderr, lookupEnv)
	case "fixes":
		return runFixes(prog, args[1:], stdout, stderr, lookupEnv)
	case "bench":
		return runBench(prog, args[1:], stdout, stderr, lookupEnv)
	case "resilience":
		return runResilience(prog, args[1:], stdout, stderr, lookupEnv)
	case "go-live":
		return runGoLiveChecklist(prog, args[1:], stdout, stderr, lookupEnv)
	case "doctor":
		return runDoctor(prog, args[1:], stdout, stderr, lookupEnv)
	case "unused":
		return runUnused(prog, args[1:], stdout, stderr, lookupEnv)
	case "theme":
		return runTheme(prog, args[1:], stdout, stderr, lookupEnv)
	case "swap":
		return runSwap(prog, args[1:], stdout, stderr, lookupEnv)
	case "setup":
		return runSetup(prog, args[1:], stdout, stderr, lookupEnv)
	case "me":
		return runMe(prog, args[1:], stdout, stderr, lookupEnv)
	case "quickstart":
		return runQuickstart(prog, args[1:], stdout, stderr, lookupEnv)
	case "onboarding":
		return runOnboarding(prog, args[1:], stdout, stderr, lookupEnv)
	case "proxy":
		return runProxy(prog, args[1:], stdout, stderr, lookupEnv)
	case "auth-engine":
		return runAuthEngine(prog, args[1:], stdout, stderr, lookupEnv)
	case "explain":
		return runExplain(prog, args[1:], stdout, stderr, lookupEnv)
	case "api-resources":
		return runAPIResources(prog, args[1:], stdout, stderr, lookupEnv)
	case "rollout":
		return runRollout(prog, args[1:], stdout, stderr, lookupEnv)
	case "get":
		return runGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "label":
		return runLabel(prog, args[1:], stdout, stderr, lookupEnv)
	case "describe":
		return runDescribe(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "edit":
		return runEdit(prog, args[1:], stdout, stderr, lookupEnv)
	case "port-forward":
		return runPortForward(prog, args[1:], stdout, stderr, lookupEnv)
	case "cp":
		return runCp(prog, args[1:], stdout, stderr, lookupEnv)
	case "config":
		return runConfig(prog, args[1:], stdout, stderr, lookupEnv)
	case "context":
		return runContext(prog, args[1:], stdout, stderr, lookupEnv)
	case "prompt":
		return runPrompt(prog, args[1:], stdout, stderr, lookupEnv)
	case "agents":
		return runAgents(prog, args[1:], stdout, stderr, lookupEnv)
	case "mcp":
		return runMCP(prog, args[1:], stdout, stderr, lookupEnv)
	case "docs":
		return runDocs(prog, args[1:], stdout, stderr, lookupEnv)
	case "schema":
		return runSchema(prog, args[1:], stdout, stderr, lookupEnv)
	case "api":
		return runAPIRaw(prog, args[1:], stdout, stderr, lookupEnv)
	case "api-docs":
		return runAPIDocs(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy-link":
		return runDeployLink(prog, args[1:], stdout, stderr, lookupEnv)
	case "search":
		return runSearch(prog, args[1:], stdout, stderr, lookupEnv)
	case "views":
		return runViews(prog, args[1:], stdout, stderr, lookupEnv)
	case "janitor":
		return runJanitor(prog, args[1:], stdout, stderr, lookupEnv)
	case "disk":
		return runDisk(prog, args[1:], stdout, stderr, lookupEnv)
	case "containers":
		return runContainers(prog, args[1:], stdout, stderr, lookupEnv)
	case "system":
		return runSystem(prog, args[1:], stdout, stderr, lookupEnv)
	case "system-prune":
		return runSystemPrune(prog, args[1:], stdout, stderr, lookupEnv)
	case "network":
		return runNetwork(prog, args[1:], stdout, stderr, lookupEnv)
	case "private-access":
		return runPrivateAccess(prog, args[1:], stdout, stderr, lookupEnv)
	case "docker-guard":
		return runDockerGuard(prog, args[1:], stdout, stderr, lookupEnv)
	case "advisor":
		return runAdvisor(prog, args[1:], stdout, stderr, lookupEnv)
	case "resources":
		return runResources(prog, args[1:], stdout, stderr, lookupEnv)
	case "costs":
		return runCosts(prog, args[1:], stdout, stderr, lookupEnv)
	case "spend":
		return runSpend(prog, args[1:], stdout, stderr, lookupEnv)
	case "hook":
		return runHook(prog, args[1:], stdout, stderr, lookupEnv)
	case "heartbeat":
		return runHeartbeat(prog, args[1:], stdout, stderr, lookupEnv)
	case "file-check":
		return runFileCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "lint-migration":
		return runLintMigration(prog, args[1:], stdout, stderr, lookupEnv)
	case "preflight":
		return runPreflightNew(prog, args[1:], stdout, stderr, lookupEnv)
	case "repo-preview":
		return runRepoPreview(prog, args[1:], stdout, stderr, lookupEnv)
	case "supply-chain":
		return runSupplyChain(prog, args[1:], stdout, stderr, lookupEnv)
	case "usage":
		return runUsage(prog, args[1:], stdout, stderr, lookupEnv)
	case "ingress-limits":
		return runIngressLimits(prog, args[1:], stdout, stderr, lookupEnv)
	case "budget":
		return runBudget(prog, args[1:], stdout, stderr, lookupEnv)
	case "volumes":
		return runVolumes(prog, args[1:], stdout, stderr, lookupEnv)
	case "volumes-orphaned":
		return runVolumesOrphaned(prog, args[1:], stdout, stderr, lookupEnv)
	case "volumes-orphaned-cleanup":
		return runVolumesOrphanedCleanup(prog, args[1:], stdout, stderr, lookupEnv)
	case "roles":
		return runRoles(prog, args[1:], stdout, stderr, lookupEnv)
	case "sso":
		return runSSO(prog, args[1:], stdout, stderr, lookupEnv)
	case "session-policy":
		return runSessionPolicy(prog, args[1:], stdout, stderr, lookupEnv)
	case "teams":
		return runTeams(prog, args[1:], stdout, stderr, lookupEnv)
	case "orgs":
		return runOrgs(prog, args[1:], stdout, stderr, lookupEnv)
	case "quota":
		return runQuota(prog, args[1:], stdout, stderr, lookupEnv)
	case "members":
		return runMembers(prog, args[1:], stdout, stderr, lookupEnv)
	case "users":
		return runUsers(prog, args[1:], stdout, stderr, lookupEnv)
	case "invites":
		return runInvites(prog, args[1:], stdout, stderr, lookupEnv)
	case "email":
		return runEmail(prog, args[1:], stdout, stderr, lookupEnv)
	case "iam":
		return runIAM(prog, args[1:], stdout, stderr, lookupEnv)
	case "secrets":
		return runSecrets(prog, args[1:], stdout, stderr, lookupEnv)
	case "cloud":
		return runCloud(prog, args[1:], stdout, stderr, lookupEnv)
	case "migrate":
		return runMigrate(prog, args[1:], stdout, stderr, lookupEnv)
	case "import":
		return runImport(prog, args[1:], stdout, stderr, lookupEnv)
	case "completion":
		return runCompletion(prog, args[1:], stdout, stderr, lookupEnv)
	case "settings":
		return runSettings(prog, args[1:], stdout, stderr, lookupEnv)
	case "fields":
		return runFields(prog, args[1:], stdout, stderr, lookupEnv)
	case "git-providers":
		return runGitProviders(prog, args[1:], stdout, stderr, lookupEnv)
	case "github-app":
		return runGitHubApp(prog, args[1:], stdout, stderr, lookupEnv)
	case "compose":
		return runCompose(prog, args[1:], stdout, stderr, lookupEnv)
	case "templates":
		return runTemplates(prog, args[1:], stdout, stderr, lookupEnv)
	case "pages":
		return runPages(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "static-sites":
		return runStaticSites(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy-approvals":
		return runDeployApprovals(prog, args[1:], stdout, stderr, lookupEnv)
	case "build":
		return runBuild(prog, args[1:], stdout, stderr, lookupEnv)
	case "ai":
		return runAI(prog, args[1:], stdout, stderr, lookupEnv)
	case "environments":
		return runEnvironments(prog, args[1:], stdout, stderr, lookupEnv)
	case "summary", "catalog", "limits", "policy-tools", "mailtools":
		return runParityWave1(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprint(stderr, unknownErrorBlock(stderr, prog, nil, args))
		return exitUsage
	}
}

func rootUsage(prog string) string {
	return filterExperimentalUsage(fmt.Sprintf(`%[1]s: a scriptable client for the control plane API.

Usage:
  %[1]s up [dir] [--with postgres,redis] [--domain D] [flags]   deploy a directory with one command: infer, create or update, databases, build, domain
  %[1]s login [--device] [flags]     sign in and save a token, same as auth login
  %[1]s help topics | help <topic>    the commands of one area
  %[1]s commands --json              every command with summary and usage, for agents and completion
  %[1]s open <app> [flags]           print an app's public URLs
  %[1]s dev [status|stop] [flags]    run a private instance on this machine, apps at <app>.localhost
  %[1]s vm init|start|stop|status|shell|set|share [flags] run Levelrail in a private macOS VM with Docker inside (beta, macOS only)
  %[1]s ports [set] [--runtime vm|dev] [flags]   check dashboard and app ports on this machine, change them safely
  %[1]s builders list|add|show|pause|resume|test|remove [flags]   manage build nodes from the control plane
  %[1]s launchd install|uninstall|status|print <control-plane|agent>   per-user launchd units on macOS
  %[1]s builder join|start|stop|status|doctor|logout [flags]   use this Mac as a build-only node (experimental, APP_VM_EXPERIMENTAL=on)
  %[1]s backup <database> [--target ID] [flags]   back a database up now, same as backups trigger
  %[1]s restore <database> --latest --confirm NAME [flags]   restore a database, same as backups restore
  %[1]s projects list|get|create|delete [flags]   manage projects, same as apps projects
  %[1]s apps create [flags]         create an app
  %[1]s apps list [flags]             list apps
  %[1]s apps get <name> [flags]       show one app
  %[1]s apps deploy <name> [flags]   deploy an image to an existing app
  %[1]s apps deploy-compose <name> --file compose.yaml [flags]   deploy a Docker Compose file as an app
  %[1]s import <repo-url|image|-f file|--docker-run "..."> [--deploy] [flags]   preview or deploy anything: repo, image, docker run, compose, Dockerfile
  %[1]s git remote add|show|rotate|branch|revoke <app> [flags]   deploy with git push to your own server (beta)
  %[1]s apps rollback <name> [flags]   redeploy an older image (same endpoint as deploy)
  %[1]s apps restart <name> [flags]     recreate the running container, no image change
  %[1]s apps open <name> [--print]   open the app's public URL in your browser
  %[1]s apps status <name> [flags]   show an app's current reconcile conditions
  %[1]s apps network <name> [flags]   show the live traffic path: container port, host port, running
  %[1]s apps aliases <name> [--set a,b | --clear]   extra DNS names for this app on shared private networks
  %[1]s apps logs <name> [flags]     search an app's stored log entries
  %[1]s apps exec <name> -- <cmd> [args...]   run a command in the app's container, exits with its real exit code
  %[1]s apps run <name> [--service S] -- <cmd> [args...]   run a command once in a fresh container, exits with its exit code
  %[1]s deploy <name> [flags]        convenience alias for apps deploy
  %[1]s rollback <name> [flags]      convenience alias for apps rollback
  %[1]s restart <name> [--wait]      convenience alias for apps restart
  %[1]s databases create [flags]     create a managed database
  %[1]s databases list [flags]         list databases
  %[1]s check [DIR] [--app NAME]       check an app repo (app.yaml, compose, env keys) before deploy
  %[1]s databases get <name> [flags]   show one database
  %[1]s functions deploy|list|invoke|delete|settings|versions|rollback [flags]   image apps that sleep when idle and wake on the first request
  %[1]s models list|get|deploy|logs|delete|restart|rotate-key|gpus [flags]   AI models on GPU nodes
  %[1]s certs budget [flags]           certificates issued in the last 7 days against the warning level
  %[1]s certs ct [--run] [flags]       certificates in public Certificate Transparency logs that this server did not issue
  %[1]s certs trust list|add|remove|bundle   your own root CAs, trusted beside the system roots
  %[1]s certs library list|get|coverage|validate|add|replace|versions|rollback|remove   your own wildcard and internal CA certificates
  %[1]s domains list [flags]           list every app's domains in one call
  %[1]s dns zones|records|check|health-checks ...   DNS zones, records, delegation and propagation at Cloudflare or Route53
  %[1]s preview status|enable|disable|capture|prune <app> [flags]   deploy preview screenshots (opt-in per app)
  %[1]s previews list|delete|extend|settings|approve [flags]   per pull request preview environments
  %[1]s release-groups list|set|deploy|history|rollback       ship several apps together, in order
  %[1]s deployments list|summary|watch [flags]   deploys across all apps, filterable, with live stream
  %[1]s events tail [--app NAME] [--type PREFIX] [--json]   stream deploy and alert events
  %[1]s errors list|causes|resolve|ignore [flags]   errors of all apps, grouped by shared cause
  %[1]s environments list|create|update|delete [flags]   instance-wide dev, test, uat, production and custom environments
  %[1]s apps move-env <name> <environment-id> [--confirm]   move an app to another environment
  %[1]s databases move-env <name> <environment-id> [--confirm]   move a database to another environment
  %[1]s backups list|trigger|restore <database> [flags]   database backup history, manual trigger, and restore
  %[1]s databases link-login <name> --app APP [--yes|--undo]   give a linked app its own login
  %[1]s databases maintain <name> [--table T --action A]   vacuum, analyze or reindex
  %[1]s databases drill-assert <name> [--sql Q|--clear]    check restore drills against a query
  %[1]s apps rebuild-schedule <app> [--weekly|--cron E|--off]   recurring rebuild without cache
  %[1]s apps git-source build-args <app> [--arg K=V] [--secret NAME]   build arguments and secrets
  %[1]s apps errors issue, incidents issue                 open a repository issue from an error or action item
  %[1]s import processes <user@host> --ssh-key F --fingerprint FP   preview PM2 and systemd apps
  %[1]s pitr enable|disable|status|base-backups|restore <database> [flags]   point-in-time restore (postgres only)
  %[1]s app-volume-backups list|trigger|restore <app> <volume> [flags]   app volume backup history, manual trigger, and restore
  %[1]s cloudflare-tunnel get|set|disconnect [flags]   expose the control plane through a Cloudflare Tunnel
  %[1]s tailscale status|connect|serve|unserve|disconnect [flags]   reach the dashboard and apps over your tailnet
  %[1]s vault get|set|disconnect [flags]               configure resolving app secrets from an external HashiCorp Vault
  %[1]s channels list|create|delete|test|kinds [flags]          manage notification channels (Slack, Discord, Telegram, email, Pushover, webhook)
  %[1]s push-subscriptions list|revoke [flags]             list or revoke registered browser push subscriptions
  %[1]s alerts silences|silence|maintenance|history        mute alerts, schedule maintenance windows, review alert history
  %[1]s status-page get|set|preview|components|incidents    manage the opt-in public status page
  %[1]s mcp-clients create|list|delete                      pre-register OAuth clients for remote MCP (experimental, root only)
  %[1]s monitors create|list|results|delete                 uptime monitors (http, api, tcp, tls, dns, ping, heartbeat), turn on in Settings, Runtime settings
  %[1]s commit-signing show|set <app> [--require] [--keys-file FILE]   deploy only commits signed by an allowed SSH key (off by default)
  %[1]s env pull|push <app> [--file .env] [flags]   sync an app's env vars with a local .env file
  %[1]s shared-env list|set|delete|usage|rotate --scope SCOPE --id ID [flags]   manage project/organization/environment-scoped shared env vars, plain or secret
  %[1]s backup-targets list|get|create|update|delete [flags]   manage connected S3-compatible backup destinations
  %[1]s device-configs list|add|run|versions|diff|delete        back up router and switch configurations
  %[1]s host-config list|capture|files|preview|restore          snapshot and restore server configuration files
  %[1]s storage providers|list|add|test|delete [flags]   manage S3-compatible storage destinations (AWS S3, R2, B2, MinIO, Wasabi, custom)
  %[1]s logs archive set|status|remove, logs dump|ls|fetch [flags]   archive node-local logs to a storage destination
  %[1]s logs search|failure <app> [flags]   search stored logs by text, level, container and JSON fields; show the failing container's last lines
  %[1]s metrics query|top|investigate [flags]   downsampled series with period comparison, top apps, and the spike investigation view
  %[1]s traffic export sinks list|add|set|rm|test|status [flags]   export edge requests to an analytics vendor (PostHog, OTLP, webhook), no visitor identity by default
  %[1]s traffic <app> [--since 5m|1h|24h|7d] [--watch] [flags]   request rate, errors and p50/p95/p99 latency per app and replica, slow routes, SLO burn
  %[1]s cache status|rules|purge|history <app> [flags]   response cache at the ingress: hit rate, rules, purge by URL, prefix, tag or all
  %[1]s forms list|recent|create|update|snippet|fields|test|delete|submissions|spam|unspam|remove|export <app> [flags]   form capture endpoints for static sites with spam trap, inbox and CSV export
  %[1]s builds list|show|cancel|retry|cache|prune [flags]   build queue and history, cancel and retry, BuildKit cache inventory and prune preview
  %[1]s images load <file.tar|-> [--app NAME] [--deploy] [--yes]   load a docker save archive without a registry
  %[1]s images list|layers|gc|verify [flags] image inventory per node with size and owners, layer breakdown, retention GC that keeps rollback targets, signature check
  %[1]s bootstrap-script list|show|create|delete [flags]   saved cloud-init scripts appended to new cloud nodes
  %[1]s registries dockerhub tags <image> [flags]   browse Docker Hub tags with size, update time and pull limit
  %[1]s registry-credentials list|get|create|update|delete [flags]   manage private container registry pull credentials
  %[1]s network-shares discover|list|get|create|update|delete|test   manage NFS/CIFS shares, find NAS hosts
  %[1]s nas list|set|health|delete [flags]                      NAS disk and volume health over SNMPv3
  %[1]s external-apps list|claim|get|logs|start|stop|set-project|release   stacks another tool runs, shown as they are
  %[1]s network-devices list|add|update|delete [flags]          routers, switches and other gear, and whether they answer
  %[1]s network-devices scan|ports|lan-address [flags]          find hosts, forward router ports, repair after an address change
  %[1]s private-networks list|map|create|set|delete|allow|deny|apply [flags]    private networks and app to app allow rules
  %[1]s firewall list|allow|deny|delete [flags]                 manage declarative host firewall rules
  %[1]s security posture|host|sessions|policy                   security score, sessions and devices, security policy
  %[1]s registry status|enable|disable [flags]                 manage Levelrail's own built-in container registry
  %[1]s flags create|list|get|set|delete [flags]              manage feature flags, read live by a running app via GET /api/v1/flags/evaluate/{key}
  %[1]s pipelines list|validate|save|delete|run|runs|logs|cancel|approve [flags]   CI/CD pipelines: run, watch, approve, cancel
  %[1]s dashboards list|show|create|export|import|delete [flags]   custom dashboards of metric, log, deploy and cost widgets, exported as JSON for version control
  %[1]s tags list|create|delete|apps [flags]                manage tags, always identified by name, arbitrary labels for organizing and filtering apps
  %[1]s lb show|set|clear|status|export|import <app> [flags]  load balancer across an app's replicas: config, live upstreams, terraform/cdk/cloudformation/caddy export
  %[1]s apply -f file|dir|- [--dry-run] [--prune --source S] [flags]   converge to YAML resource files: plan, diff, apply
  %[1]s diff -f dir [flags]                                    drift between the files and live state, exit 2 when they differ
  %[1]s drift [--app A] | drift fix <id> [flags]              saved changes not live yet and stale proxy routes
  %[1]s inventory [--format csv|md] [flags]                   apps, sites and databases with image, domains, last deploy and backup
  %[1]s export [--project P] [--app A] [-o dir|-] [flags]      write live state as stable resource files
  %[1]s stack list|show|create|plan|apply|history|show-revision|diff|rollback|pin|unpin|unlock|delete|settings|drift|adopt-from-export <name> [flags]   stacks: named, versioned sets of resources with revisions and rollback
  %[1]s export destinations list|create|test|status|enable|disable|delete, export audit   send logs, audit events and metrics to your own tools
  %[1]s otel destinations list|add|test|remove                 OTLP/HTTP metric and log export to your own collector
  %[1]s event-webhooks list|create|test|deliveries|replay|enable|disable|rotate-secret|delete   signed outbound event webhooks with a delivery log
  %[1]s cloudflare connect|status|scopes|test|disconnect   one Cloudflare API token with a feature matrix of what it can do
  %[1]s sandbox account|box|snapshot [flags]                  Beta: InstaBox boxes that delete themselves
  %[1]s webhooks deliveries list|show|redeliver   attempt log (status, duration, error) for outbound webhooks, with redelivery
  %[1]s signers list|add|remove|test [flags]                      trusted image signers for the signature policy rule
  %[1]s policy list|set|check [flags]                           deploy guardrails: registries, probes, limits, mounts, labels, replicas
  %[1]s app-types list|apply|check [flags]                      admin-defined app types and spec conformance checks
  %[1]s instance show [flags]                                  Instance ID, fingerprint, Backup set ID and pin status of the server
  %[1]s maintenance list|create|delete [flags]              scheduled maintenance windows with banner, status page and optional deploy freeze
  %[1]s calendar status|create|revoke                      private .ics link with maintenance windows and certificate expiry
  %[1]s cdn overview [--window 1h]                          fleet traffic, edge cache hit rate and per-node request share
  %[1]s apps tag <name> <tag> [flags]                          attach a tag (by name) to an app
  %[1]s apps untag <name> <tag> [flags]                        detach a tag (by name) from an app
  %[1]s clusters connect|list|show|test|nodes|namespaces|disconnect|rbac   connected Kubernetes clusters
  %[1]s service-map [--window 1h] [flags]                    app to app calls, errors and p95 from traces
  %[1]s nodes list|get|delete [flags]                        manage nodes
  %[1]s nodes join-token [flags]                             mint a one-time node enrollment token
  %[1]s nodes cordon|uncordon|drain|health|workloads <id> [flags]   node scheduling and maintenance
  %[1]s nodes mesh|rotate-key [id] [flags]                          WireGuard mesh status and key rotation
  %[1]s status [flags]                                        control plane status, including local Docker daemon reachability
  %[1]s upgrade [--no-backup] [flags]                          preflight checks, backup, and the command that upgrades (never upgrades itself)
  %[1]s upgrade --list [--channel stable|beta|all]             last 5 releases with a database schema compatibility verdict
  %[1]s upgrade --rollback-plan <version>                      read-only rollback preview, applied on the host
  %[1]s upgrade --rollback <version> --yes                     roll back to a release this host kept (binary only)
  %[1]s upgrade retry|rollback|cancel <attempt>                re-run a failed upgrade attempt, restore its pre-upgrade restore point, or cancel a running one
  %[1]s upgrade --history [--json] | --ack <id>                recorded upgrades, rollbacks and installs, and acknowledging one
  %[1]s updates pending                                        every pending update with risk and undo
  %[1]s updates restore-points list|restore <id> [--yes]       pre-upgrade restore points and putting one back
  %[1]s version [flags]                                       running control plane version, and whether a newer release is published
  %[1]s feedback [bug|idea|question] [--title T] [--print]     open a prefilled GitHub issue in the browser, no telemetry
  %[1]s uninstall [--plan]                                     remove Levelrail parts from this Mac, asking about each
  %[1]s update [--check] [--version TAG] [--dry-run] [--yes]  check for a newer CLI release, or replace this binary with a verified one
  %[1]s changelog [--limit N] [flags]                         recent release notes from the control plane's own CHANGELOG.md
  %[1]s ai-control status|set|revoke-agents [flags]           what agents and AI may do: off, observe, operate, admin
  %[1]s network mesh status|enable|disable [flags]            the WireGuard mesh between nodes
  %[1]s docker-guard status|set [flags]                       the Docker API allowlist proxy: off, audit, enforce
  %[1]s private-access status|check|revert [flags]       Tailscale or WireGuard link, app URLs on it, and what is public
  %[1]s audit-log [flags]                                     who changed what, --format csv to export
  %[1]s time-machine list|show|diff|save|restore|label|pin|unpin    see who changed what and put it back, plan first
  %[1]s audit-verify [flags]                                  check the audit log for edited, removed or cut-off entries
  %[1]s audit-anchor-key [flags]                              print the public key that verifies signed audit anchors
  %[1]s receipts verify <file> [--key key]                    check a signed deploy receipt offline
  %[1]s audit-purge [flags]                                 delete audit log entries past the retention window now
  %[1]s diagnose <app|database|domain|node> <name> [flags]    why isn't this running: ranked causes, evidence and next actions
  %[1]s platform-receipt [flags]                              what this control plane did: deploys, backups, restores proven
  %[1]s attention [flags]                                     everything failing right now: apps, nodes, certificates, doctor checks
  %[1]s tui [--read-only] [flags]                             interactive terminal UI: apps, databases, deploys, logs, restart
  %[1]s summary <area>               read-only roll-ups: backups, security, usage, slo, cloud, sleep and more
  %[1]s catalog <list>               built-in templates, presets, schemas and field descriptors
  %[1]s limits <kind>-show|set|clear <id>  resource limits per environment, project or team
  %[1]s policy-tools validate|preview|match|versions|render   check access policies before attaching
  %[1]s mailtools <subcommand>       mail template history, test sends, system email keys
  %[1]s advisor findings|summary|apply|dismiss|snooze [flags]  resource advice (beta): limits, idle apps, database tuning
  %[1]s resources list|tag|untag|views [flags]                 every app, database, node, domain, bucket and network in one list, tags, bulk tag with --dry-run, saved views
  %[1]s supply-chain gate show|set open|closed [flags]         scan gate behaviour when a scan fails
  %[1]s supply-chain search <package|advisory-id> [flags]      running apps that ship a package or advisory
  %[1]s supply-chain policy get|set <project> [off|warn|enforce|inherit]   per-project scan policy
  %[1]s hook deploy|pipeline|image-update|pages <id> [token]   trigger a CI hook with its own secret, no login
  %[1]s hook status <token>          read a shared pipeline run status
  %[1]s heartbeat <token> [--signal start|fail]   ping a cron or job monitor
  %[1]s file-check baseline|compare  report changed system files on this machine
  %[1]s lint-migration <file|->      flag risky SQL in a migration, exits 1 on findings
  %[1]s preflight --image IMG [flags]   pre-deploy checks for an app that does not exist yet
  %[1]s repo-preview <repo-url>      show what is detected in a git repository
  %[1]s usage report|settings|budgets [flags]                  cost showback per app, project and team
  %[1]s spend caps list|status|set|rm|dry-run|override        per app and project spend caps with a deploy guard and a pause preview
  %[1]s costs explore|budgets [flags]                         cost explorer with forecast and movers, named budgets with alerts and a 100%% action
  %[1]s ingress-limits show|set|clear APP [flags]             per-app request body cap
  %[1]s budget show|set|clear APP [flags]                      per-app monthly egress and cost cap with throttle or pause
  %[1]s budget [set|delete] project|team ID [flags]            alias for usage budgets
  %[1]s init [--dry-run] [--force] [--yes] [flags]            detect the stack, write app.yaml, AGENTS.md and .mcp.json for AI agents
  %[1]s bench run --url URL [flags]                           load and failover benchmark: open-loop rate, latency percentiles, ingress overhead
  %[1]s bench soak [flags]                                    churn a control plane and fail on RSS, goroutine, FD or WAL growth
  %[1]s bench chaos <list|run|report|disk|free-space> [flags]              failure scenarios measured on local containers, recorded for the resilience report
  %[1]s resilience check [--simulate] [--fix] [flags]         will apps keep serving if the control plane is down (dry run)
  %[1]s doctor [flags]                                        health checks (same as the dashboard Doctor page), --fix applies safe fixes
  %[1]s swap [--apply] [--size-mb N] [flags]                    low memory hosts: print the swapfile commands (dry run), --apply as root creates it
  %[1]s go-live <app> [domain] [--wait] [--timeout 5m] [flags]  the guided checklist from deploy to https, exits non-zero until live with --wait
  %[1]s setup status|next|skip|undo|reset [flags]             the Get started checklist: what is left before production
  %[1]s me appearance [get|set <file|->|reset] [flags]       your dashboard look, synced to your account (reset needs --yes)
  %[1]s onboarding status|skip|reset [flags]                  your first-run flow (reset needs --yes)
  %[1]s quickstart [show|skip ID|unskip ID|dismiss|reset]     your first-deploy checklist
  %[1]s proxy [--domain D] [--verify] [flags]                 put the dashboard behind the proxy that owns ports 80 and 443
  %[1]s proxy setup|install|status|apply|verify|disable [flags] let this server manage its routes in that proxy (Traefik)
  %[1]s explain <kind[.field]>                                 document a resource kind or field from the embedded schema
  %[1]s api-resources                                         list resource kinds
  %[1]s rollout status|history|undo|restart <app>             kubectl style aliases over deploy commands
  %[1]s config get-contexts|current-context|use-context       switch between saved profiles
  %[1]s get <kind> [name] [-o wide|json|yaml|name] [-l SEL]   list or show apps, databases and nodes
  %[1]s describe <kind> <name>                                 one resource with conditions and recent events
  %[1]s delete <kind> <name> [--yes]                           delete an app or a database
  %[1]s edit app <name> [--yes]                                edit the app document in $EDITOR and apply it
  %[1]s port-forward <app|db/name> [LOCAL:]REMOTE              friendly alias over the app and database tunnels
  %[1]s cp <app/volume:path> <local>                           copy a file to or from an app volume
  %[1]s mcp add <client> [--yes] [--dry-run]                  add the MCP server to a client config, token by env reference
  %[1]s mcp install <client> [--write] [--url URL]            print or merge the remote MCP entry for claude-desktop, cursor, vscode, claude-code
  %[1]s docs [--format markdown|json] [--out-dir DIR]        dump the command tree with help text, offline
  %[1]s api <path> [-X METHOD] [-f key=value] [--input FILE]  call any API route with your profile
  %[1]s api-docs [flags]                                      every registered HTTP route, the same data as Settings > API explorer
  %[1]s deploy-link --image REF --name N --port P [flags]     print a "Deploy with" link and README button for an image, git repo or template
  %[1]s containers [flags]                                    every container on this node, managed by %[1]s or not
  %[1]s archive ls|create|restore|verify|download|delete|policy [flags]   archive cold audit, deploy and pipeline rows into bundles and bring them back
  %[1]s control-plane-backups list|create|download|verify|delete [flags]   snapshot, verify and export the control plane's own database
  %[1]s control-plane rehydrate plan|run|status [flags]   whole-server recovery: restore data for every app, database and volume
  %[1]s system address [--domain NAME] [flags]              show this server's public IPs and the DNS records to create
  %[1]s search <query...> [--kind K] [flags]                  find apps, databases, nodes, templates, settings and actions; search saved list|add|rm keeps queries
  %[1]s views list|save|delete|apply [--list L] [flags]       saved list filters for apps, databases, domains, builds and deployments, private or shared with your team
  %[1]s janitor <status|run|policy> [flags]                   automatic cleanup of unused images, build cache, volumes and old deploy attempts
  %[1]s unused [flags]                                        stopped apps, unreferenced secrets and dead domains (read only)
  %[1]s disk gc [--apply] [--if-needed] [flags]               preview or remove unused images and idle build cache, reclaimable bytes by category
  %[1]s system-prune [flags]                               remove stopped containers, dangling images, and unused volumes/build cache, fleet-wide
  %[1]s volumes export|import <app> <volume> [flags]          move a volume out of or into Levelrail as a tar.gz
  %[1]s volumes-orphaned [flags]                              list this instance's named volumes no app or database references any more
  %[1]s volumes-orphaned-cleanup --names name1,name2 [flags]   remove exactly the named orphaned volumes, after re-confirming each is still orphaned
  %[1]s users list|create|set-abilities|delete|roles [flags]   manage users and their abilities, directly or via a curated role
  %[1]s roles list|create|update|delete [flags]                stored roles, including the guest role and custom roles
  %[1]s users role set <user> <role> [flags]                   assign a stored role to a user
  %[1]s users grants get|set <user> [--environment ID ...]     the environments a guest user can see
  %[1]s invites create|list|resend|revoke [flags]              list and revoke invites; create and resend need the dashboard
  %[1]s teams list|create|show|rename|delete|use|roles|transfer|events|members|invites   teams, their members, roles and invitations
  %[1]s quota show|set|clear <team|project|environment> <id> [flags]  per-team, project and environment limits on apps, databases, memory, CPU and previews
  %[1]s orgs show|rename|set-slug|set-description|avatar <org> ...   organization profile (name, slug, description, avatar) and home summary
  %[1]s members list|set-role|remove|leave <team> ...          shortcut for "teams members"
  %[1]s --team ID [--project ID] <command> ...                 narrow any command to one team or project (also APP_TEAM, APP_PROJECT, "teams use")
  %[1]s iam policies create|list|get|update|delete|attach|detach|attachments [flags]   resource-scoped Allow/Deny policies, additive on top of --abilities
  %[1]s iam templates list|apply <id> [--param KEY=VALUE] [--attach-user ID|--attach-token ID]   ready-made policies (read-only, guest-one-environment, deployer-nonprod, ...)
  %[1]s secrets generate-master-key --out PATH   write a new master key file (local, no API call)
  %[1]s secrets rotate-master-key --new-key-file PATH [flags]   rotate the envelope-encryption master key
  %[1]s secrets binding-status|rebind [flags]   count and bind secret values not yet bound to their slot
  %[1]s auth login [flags]             authenticate and persist a new API token
  %[1]s auth login --profile NAME [flags]   authenticate and save it under a named profile instead of overwriting "default"
  %[1]s auth whoami [flags]           show who the current token authenticates as
  %[1]s profile list [flags]           list configured credentials profiles and their API URLs
  %[1]s tokens create|list|revoke [flags]   manage API tokens (requires a live session, see "%[1]s tokens -h")
  %[1]s mobile pair|devices [flags]   pair a phone with the mobile app and manage paired phones
  %[1]s server-links list|show|status|invite|accept|phrase|confirm|grants|suspend|resume|revoke [flags]   link this server to another one and choose what it may see
  %[1]s pairings list|revoke [flags]   list and revoke pending CLI, mobile and node pairing codes
  %[1]s plugins list|show|inspect|install|upgrade|approve|enable|disable|restart|uninstall|run|trust [flags]   signed plugins (needs the plugins experimental feature)
  %[1]s import apps --from coolify|dokploy|caprover --url URL --token-stdin --plan   move apps from another platform (start here)
  %[1]s migrate coolify|dokploy|caprover --url URL --token TOKEN [flags]   older per-source commands, "%[1]s migrate -h" says which to use
  %[1]s import platform coolify|dokploy|caprover|heroku|vercel|render --url URL [flags]   import apps from another platform, see "%[1]s import platform -h"
  %[1]s import record PLATFORM --url URL --out DIR [flags]   write redacted response fixtures from a source platform, see "%[1]s import record -h"
  %[1]s import gap DIR [--json]   offline: compare a recording with what the importer reads, see "%[1]s import gap -h"
  %[1]s import config [dir] [--out FILE] [--strict] [--json]   offline: propose an app.yaml from Procfile, app.json and vercel.json, see "%[1]s import config -h"
  %[1]s import compose --file F --project P [--dry-run]   one app or managed database per compose service, see "%[1]s import compose -h"
  %[1]s import compose-ref [dir] [--write DIR] [--json]   offline: emit documents for the image services of compose files, see "%[1]s import compose-ref -h"
  %[1]s import deploy-yml|portainer|railway|do-app|cloud-run|fly|netlify|quadlet|swarm FILE [--write DIR] [--json]   offline: emit documents from a deploy.yml, a Portainer stack, a railway.json/railway.toml, a .do/app.yaml, a Cloud Run service YAML, a fly.toml, a netlify.toml, Podman Quadlet units or a Swarm stack file, see "%[1]s import railway -h"
  %[1]s import adopt discover [name] [flags]   read-only preview of containers on this host that are not managed here, see "%[1]s import adopt -h"
  %[1]s import adopt folders <path> | move <path> <project> --yes   move compose projects from a folder on this server in, with their data
  %[1]s import takeover plan|run|status|rollback [flags]   move this server's ports 80 and 443 from the old proxy to the built-in ingress, see "%[1]s import takeover -h"
  %[1]s link [<app>]                                      remember an app for this directory, so deploy, logs and env need no app name
  %[1]s commands search <words>                           find the right command, also "%[1]s help <words>"
  %[1]s completion bash|zsh|fish|powershell               print a shell completion script, see "%[1]s completion -h"
  %[1]s settings oauth|email|ingress|ai-assistant get|set [flags]   configure OAuth sign-in, outbound email, ingress/ACME, and the BYOK AI assistant
  %[1]s fields [RESOURCE] [flags]                         list form field descriptors (types, flags, visibility) of a resource
  %[1]s git-providers [flags]                             connection status and capabilities for every git provider in one call
  %[1]s github-app status|disconnect|repos|branches|use-as-source [flags]   check/forget a GitHub App connection, browse and use its repos
  %[1]s templates list|get|deploy|install [flags]         browse, deploy and install from the curated service catalog
  %[1]s compose deploy|status|logs|redeploy|rollback|down  run a Docker Compose file as one stack
  %[1]s pages deploy|list|show|delete|rollback|deploys|promote|domains|routes [flags]   publish a folder or .zip as a static site
  %[1]s static-sites list|delete|routes [flags]            list build.type: static apps, remove an orphaned site, show and test routing rules
  %[1]s deploy-approvals list|get|approve|reject [flags]   two-person approval gate on a deploy/promote into a protected environment
  %[1]s build detect|branches --repo-url URL [flags]       check what framework a public repo would build as, or list its branches
  %[1]s backups restores <database> [flags]                database restore attempt history
  %[1]s ai chat "<message>" [--session ID] [flags]          talk to the in-app AI assistant, streamed
  %[1]s ai sessions list|get|delete|resolve [flags]         manage chat sessions and pending tool-call confirmations
  %[1]s pitr restores <database> [flags]                   point-in-time restore attempt history
  %[1]s app-volume-backups restores <app> <volume> [flags]   volume restore attempt history

Auth and target:
  --no-color              disable ANSI color (also NO_COLOR and CI mode)
  --no-input, --non-interactive
                          never prompt: a command that needs input fails and names the
                          flag to pass (also LEVELRAIL_NON_INTERACTIVE=1, CI=1,
                          LEVELRAIL_CI=1, or stdin or stdout not a terminal)
  --insecure-http         allow sending the token over plain http to a non-loopback host
                          (default: refused; APP_INSECURE_HTTP=1 does the same)
  --debug                 trace every outgoing request's method, URL, and
                          response status/timing to stderr (never stdout);
                          Authorization and any token are always redacted
  --token, %[2]s          API token
  --api-url, %[3]s      control plane base URL (default %[4]s)
  --profile, %[5]s        named credentials profile to use (default "%[6]s")
  or a credentials file at ~/.config/%[1]s/credentials, INI-style, with a
  [default] section (and any named [profile] sections alongside it), each
  holding its own %[2]s=... and %[3]s=... lines. An operator managing more
  than one control plane saves each under its own name via
  "%[1]s auth login --profile NAME" and switches between them with
  --profile/%[5]s, without re-authenticating or overwriting anything.
  An explicit --token/--api-url flag always wins over the resolved
  profile, the same "flag beats everything" precedence every other
  command in this CLI already follows.

Run "%[1]s apps -h", "%[1]s databases -h", or "%[1]s <command> <subcommand> -h" for more.
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, envProfile, defaultProfile))
}
