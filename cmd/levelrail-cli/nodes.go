package main

import (
	"fmt"
	"io"
	"os"
)

// Routes are AbilityRoot-gated server-side, so the token must carry the root ability.
func runNodes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, nodesUsage(prog))
		return exitUsage
	}

	sub, rest := args[0], args[1:]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, nodesUsage(prog))
		return exitOK
	case "list":
		return runNodesList(prog, rest, stdout, stderr, lookupEnv)
	case "open":
		return runDashboardOpen(prog, "nodes", "node id", rest, stdout, stderr, lookupEnv)
	case "bmc":
		return runNodesBMC(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "get":
		return runNodesGet(prog, rest, stdout, stderr, lookupEnv)
	case "delete":
		return runNodesDelete(prog, rest, stdout, stderr, lookupEnv)
	case "import":
		return runNodesImport(prog, rest, stdout, stderr, lookupEnv)
	case "assets":
		return runNodesAssets(prog, rest, stdout, stderr, lookupEnv)
	case "reclaimable":
		return runSqueezeReport(prog, rest, stdout, stderr, lookupEnv)
	case "addresses":
		return runNodesAddresses(prog, rest, stdout, stderr, lookupEnv)
	case "join-token":
		return runNodesJoinToken(prog, rest, stdout, stderr, lookupEnv)
	case "join-tokens":
		return runNodesJoinTokens(prog, rest, stdout, stderr, lookupEnv)
	case "revoke-join-token":
		return runNodesRevokeJoinToken(prog, rest, stdout, stderr, lookupEnv)
	case "bulk":
		return runNodesBulk(prog, rest, stdout, stderr, lookupEnv)
	case "cordon":
		return runNodesCordon(prog, rest, stdout, stderr, lookupEnv)
	case "set-labels":
		return runNodesSetLabels(prog, rest, stdout, stderr, lookupEnv)
	case "copy-settings":
		return runNodesCopySettings(prog, rest, stdout, stderr, lookupEnv)
	case "wait":
		return runNodesWait(prog, rest, stdout, stderr, lookupEnv)
	case "wake":
		return runNodesWake(prog, rest, stdout, stderr, lookupEnv)
	case "uncordon":
		return runNodesUncordon(prog, rest, stdout, stderr, lookupEnv)
	case "undrain":
		return runNodesUndrain(prog, rest, stdout, stderr, lookupEnv)
	case "retire":
		return runNodesRetire(prog, rest, stdout, stderr, lookupEnv)
	case "drain":
		return runNodesDrain(prog, rest, stdout, stderr, lookupEnv)
	case "build-pool":
		return runNodesBuildPool(prog, rest, stdout, stderr, lookupEnv)
	case "build-trust":
		return runNodesBuildTrust(prog, rest, stdout, stderr, lookupEnv)
	case "workloads":
		return runNodesWorkloads(prog, rest, stdout, stderr, lookupEnv)
	case "health":
		return runNodesHealth(prog, rest, stdout, stderr, lookupEnv)
	case "patch-status":
		return runNodesPatchStatus(prog, rest, stdout, stderr, lookupEnv)
	case "patch":
		return runNodesPatch(prog, rest, stdout, stderr, lookupEnv)
	case "patch-batch":
		return runNodesPatchBatch(prog, rest, stdout, stderr, lookupEnv) // alias of "nodes patch batch"
	case "disk-grow":
		return runNodesDiskGrow(prog, rest, stdout, stderr, lookupEnv)
	case "patch-window":
		return runNodesPatchWindow(prog, rest, stdout, stderr, lookupEnv)
	case "gpu-setup":
		return runNodesGPUSetup(prog, rest, stdout, stderr, lookupEnv)
	case "os-updates":
		return runNodesOSUpdates(prog, rest, stdout, stderr, lookupEnv)
	case "hardware":
		return runNodesHardware(prog, rest, stdout, stderr, lookupEnv)
	case "events":
		return runNodesEvents(prog, rest, stdout, stderr, lookupEnv)
	case "doctor":
		return runNodesDoctor(prog, rest, stdout, stderr, lookupEnv)
	case "timeline":
		return runNodesTimeline(prog, rest, stdout, stderr, lookupEnv)
	case "agent-update":
		return runNodesAgentUpdate(prog, rest, stdout, stderr, lookupEnv)
	case "version-skew":
		return runNodesVersionSkew(prog, rest, stdout, stderr, lookupEnv)
	case "metrics":
		return runNodesMetrics(prog, rest, stdout, stderr, lookupEnv)
	case "thresholds":
		return runNodesThresholds(prog, rest, stdout, stderr, lookupEnv)
	case "pressure":
		return runNodesPressure(prog, rest, stdout, stderr, lookupEnv)
	case "io":
		return runNodesIO(prog, rest, stdout, stderr, lookupEnv)
	case "kernel-events":
		return runNodesKernelEvents(prog, rest, stdout, stderr, lookupEnv)
	case "disks":
		return runNodesDisks(prog, rest, stdout, stderr, lookupEnv)
	case "add-disk":
		return runNodesAddDisk(prog, rest, stdout, stderr, lookupEnv)
	case "patch-safety":
		return runNodesPatchSafety(prog, rest, stdout, stderr, lookupEnv)
	case "runtime-update":
		return runNodesRuntimeUpdate(prog, rest, stdout, stderr, lookupEnv)
	case "apply-settings":
		return runNodesProfileCopy(prog, rest, stdout, stderr, lookupEnv)
	case "storage-pools":
		return runNodesStoragePools(prog, rest, stdout, stderr, lookupEnv)
	case "threats":
		return runNodesThreats(prog, rest, stdout, stderr, lookupEnv)
	case "accounts":
		return runNodesAccounts(prog, rest, stdout, stderr, lookupEnv)
	case "gpu-metrics":
		return runNodesGPUMetrics(prog, rest, stdout, stderr, lookupEnv)
	case "transfer":
		return runNodesTransfer(prog, rest, stdout, stderr, lookupEnv)
	case "resource-usage":
		return runNodesResourceUsage(prog, rest, stdout, stderr, lookupEnv)
	case "capacity-forecast":
		return runNodesCapacityForecast(prog, rest, stdout, stderr, lookupEnv)
	case "scale-in":
		return runNodesScaleIn(prog, rest, stdout, stderr, lookupEnv)
	case "guardrails":
		return runNodesGuardrails(prog, rest, stdout, stderr, lookupEnv)
	case "capacity":
		return runNodesCapacity(prog, rest, stdout, stderr, lookupEnv)
	case "cleanup":
		return runNodesCleanup(prog, rest, stdout, stderr, lookupEnv)
	case "autopilot":
		return runNodesAutopilot(prog, rest, stdout, stderr, lookupEnv)
	case "mesh":
		return runNodesMesh(prog, rest, stdout, stderr, lookupEnv)
	case "rotate-key":
		return runNodesRotateKey(prog, rest, stdout, stderr, lookupEnv)
	case "rejoin-mesh":
		return runNodesRejoinMesh(prog, rest, stdout, stderr, lookupEnv)
	case "reenroll-token":
		return runNodesReenrollToken(prog, rest, stdout, stderr, lookupEnv)
	case "baseline":
		return runNodesBaseline(prog, rest, stdout, stderr, lookupEnv)
	case "host-key":
		return runNodesHostKey(prog, rest, stdout, stderr, lookupEnv)
	case "revoke-cert":
		return runNodesRevokeCert(prog, rest, stdout, stderr, lookupEnv)
	case "security":
		return runNodesSecurity(prog, rest, stdout, stderr, lookupEnv)
	case "certs":
		return runNodesCerts(prog, rest, stdout, stderr, lookupEnv)
	case "cert":
		return runNodesCert(prog, rest, stdout, stderr, lookupEnv)
	case "providers":
		return runNodesProviders(prog, rest, stdout, stderr, lookupEnv)
	case "provision":
		return runNodesProvision(prog, rest, stdout, stderr, lookupEnv)
	case "provisions":
		return runNodesProvisions(prog, rest, stdout, stderr, lookupEnv)
	case "ssh-provision":
		return runNodesSSHProvision(prog, rest, stdout, stderr, lookupEnv)
	case "ssh-provisions":
		return runNodesSSHProvisions(prog, rest, stdout, stderr, lookupEnv)
	case "topology":
		return runNodesTopology(prog, rest, stdout, stderr, lookupEnv)
	case "traffic":
		return runNodesTraffic(prog, rest, stdout, stderr, lookupEnv)
	case "add":
		return runNodesAdd(prog, rest, stdout, stderr, lookupEnv)
	case "move":
		return runNodesMove(prog, rest, stdout, stderr, lookupEnv)
	case "moves":
		return runNodesMoves(prog, rest, stdout, stderr, lookupEnv)
	case "resources":
		return runNodesResources(prog, rest, stdout, stderr, lookupEnv)
	case "drains":
		return runNodesDrains(prog, rest, stdout, stderr, lookupEnv)
	case "taint":
		return runNodesTaint(prog, rest, stdout, stderr, lookupEnv)
	case "reserve":
		return runNodesReserve(prog, rest, stdout, stderr, lookupEnv)
	case "ssh-guard":
		return runNodesSSHGuard(prog, rest, stdout, stderr, lookupEnv)
	case "maintenance":
		return runNodesMaintenance(prog, rest, stdout, stderr, lookupEnv)
	case "groups":
		return runNodesGroups(prog, rest, stdout, stderr, lookupEnv)
	case "label":
		return runNodesLabel(prog, rest, stdout, stderr, lookupEnv)
	case "labels":
		return runNodesLabels(prog, rest, stdout, stderr, lookupEnv)
	case "targets":
		return runNodesTargets(prog, rest, stdout, stderr, lookupEnv)
	case "zones":
		return runNodesZones(prog, rest, stdout, stderr, lookupEnv)
	case "domains":
		return runNodesDomains(prog, rest, stdout, stderr, lookupEnv)
	case "preflight":
		return runNodesPreflight(prog, rest, stdout, stderr, lookupEnv)
	case "simulate":
		return runNodesSimulate(prog, rest, stdout, stderr, lookupEnv)
	case "failure":
		return runNodesFailure(prog, rest, stdout, stderr, lookupEnv)
	case "failure-policy":
		return runNodesFailurePolicy(prog, rest, stdout, stderr, lookupEnv)
	case "failure-timeline":
		return runNodesFailureTimeline(prog, rest, stdout, stderr, lookupEnv)
	case "lost":
		return runNodesLost(prog, rest, stdout, stderr, lookupEnv)
	case "failure-resolve":
		return runNodesFailureResolve(prog, rest, stdout, stderr, lookupEnv)
	case "allocations":
		return runNodesAllocations(prog, rest, stdout, stderr, lookupEnv)
	case "placement":
		return runNodesPlacement(prog, rest, stdout, stderr, lookupEnv)
	case "pools":
		return runNodesPools(prog, rest, stdout, stderr, lookupEnv)
	case "connectivity":
		return runNodesConnectivity(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown nodes subcommand %q\n\n", prog, sub)
		_, _ = fmt.Fprint(stderr, nodesUsage(prog))
		return exitUsage
	}
}

func nodesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes list [flags]                                          list every node
  %[1]s nodes add [--name N] [--provider P --region R --zone Z] [--mesh] [--preflight]   print a one-command join for a new server (single-use token)
  %[1]s nodes preflight <id-or-name> [--wait]                       show a node's detected labels and preflight checks with fixes
  %[1]s nodes domains                                               capacity per provider, region and zone, and single-domain warnings
  %[1]s nodes bmc <node> [flags]                                    power, sensors and event log of the management controller
  %[1]s nodes guardrails set <node> [--disk-warn-free-pct N] [--auto-clean=BOOL] [flags]   change a node's disk, inode, memory and swap thresholds
  %[1]s nodes reclaimable [flags]                                   idle apps that could give memory back (dry run)
  %[1]s nodes get <id> [flags]                                      show one node
  %[1]s nodes open <id> [--print]                                    open its dashboard page
  %[1]s nodes delete <id> [flags]                                    delete a node (fails if it still has placements, drain first)
  %[1]s nodes import --provider NAME --instance-id ID [--name N] [--mesh]   mint a join token for an existing cloud instance, nothing on the instance is changed
  %[1]s nodes join-token [create] [--builder] [flags]                 mint a one-time enrollment token, shown once
  %[1]s nodes join-tokens [flags]                                    list pending (unused, unexpired) join tokens
  %[1]s nodes revoke-join-token <id>|--all [flags]                   revoke pending join tokens at once
  %[1]s nodes cordon <id> [flags]                                    mark a node unschedulable, without evacuating it
  %[1]s nodes set-labels <id> [--region R] [--provider P] [--zone Z]  set a node's failure-domain labels
  %[1]s nodes copy-settings <from> <to> [--dry-run] [--yes]          set up a server's labels, limits and reservations like another
  %[1]s nodes uncordon <id> [flags]                                  mark a node schedulable again
  %[1]s nodes drain <id> [--target ID] [--wait] [flags]              cordon, then move every database and app off a node
  %[1]s nodes retire <id> [--target ID] [--apply] [flags]            drain a server, check it is empty, then destroy it; shows the plan first
  %[1]s nodes drains <id> [flags]                                    show a node's drains and their moves
  %[1]s nodes undrain <id> [--bring-back] [--dry-run] [flags]        reopen a drained node and move things back
  %[1]s nodes resources <id> [flags]                                 list the apps and databases placed on a node
  %[1]s nodes move <app|database> <name> [--to ID] [--wait] [flags]  move one app or database, verified, with rollback
  %[1]s nodes moves [--kind K] [--resource N] [flags]                list node moves
  %[1]s nodes moves cancel <move-id> [--wait] [flags]                cancel a move before the new copy takes over
  %[1]s nodes groups list | show <key=value[,key=value]> [flags]      device groups (label selectors)
  %[1]s nodes labels <id> [key=value ...] [flags]                    show or replace a node's labels
  %[1]s nodes label <id> <amd64|arm64|key[=value]|-key> ...           add or remove labels a pipeline runs_on can match
  %[1]s nodes taint <id> [key[=value]:Effect ...] [--clear]          show or replace the taints that keep workloads off a node
  %[1]s nodes reserve list|set|clear <id> [purpose] [flags]          keep CPU and memory of a node back from placement
  %[1]s nodes ssh-guard <node> on|off|status|unblock|allow|disallow   block repeated SSH login failures
  %[1]s nodes maintenance list|add|remove [<id>] [flags]              schedule a window that cordons a node and mutes its alerts
  %[1]s nodes placement <app|database> <name> [key=value ...]        show or set which node labels a resource requires
  %[1]s nodes targets [flags]                                        deploy targets grouped by cloud account
  %[1]s nodes zones [flags]                                          failure domains with their nodes and workloads
  %[1]s nodes simulate [--cpu M] [--memory MiB] [--count N]          dry run: where new apps would land and why
  %[1]s nodes failure --zone Z | --node ID                           dry run: where workloads go if a zone or node dies
  %[1]s nodes failure-policy get|set <id> [--mode M] [--grace S]    what happens when a node stays unreachable
  %[1]s nodes thresholds get|set <id> [--cpu N] [--memory N]       per-node CPU, memory and disk alert percents
  %[1]s nodes lost <id> [--dry-run] [--yes]                          declare a node lost, showing the plan first
  %[1]s nodes failure-resolve <id> <kind> <name> --wait|--restore    decide for an app or database with node-local data
  %[1]s nodes failure-timeline <id> [--limit N]                      what happened to a failing node, newest first
  %[1]s nodes allocations [flags]                                requested versus allocatable CPU, memory and disk per node
  %[1]s nodes connectivity [flags]                                   WireGuard health of every node pair
  %[1]s nodes assets list|export|import <file> [flags]               owner, serial and warranty records
  %[1]s nodes addresses [--conflicts] [flags]                        addresses in use and clashes
  %[1]s nodes build-trust <node> <server|managed|personal>           set a node's builder tier
  %[1]s nodes build-pool <node> <trusted|untrusted|none>             set a node's pipeline pool
  %[1]s nodes workloads <id> --accepts-app --accepts-build [flags]   set a node's accepted workload kinds
  %[1]s nodes health <id> [flags]                                    show a node's current reconcile conditions
  %[1]s nodes patch-status <id> [flags]                              show a node's latest available-OS-updates reading
  %[1]s nodes patch preview|apply|runs <id> [flags]                    preview, install and list OS package updates
  %[1]s nodes patch batch status|start|stop [flags]                  update several servers, one at a time (alias: patch-batch)
  %[1]s nodes os-updates <id> [--enabled=BOOL] [flags]               allow or refuse OS updates on a server
  %[1]s nodes hardware <id> [flags]                                  show a server's hardware health
  %[1]s nodes events <id> [--limit N] [flags]                        show a node's recent online/offline/cordon transitions
  %[1]s nodes timeline <id> [--window 24h] [flags]                  show time online and offline with an uptime figure
  %[1]s nodes doctor <id> [flags]                                   run docker, disk, clock, port, cert, heartbeat and version checks
  %[1]s nodes version-skew [flags]                                  compare agent versions with the control plane and print an upgrade order
  %[1]s nodes metrics <id> --metric NAME [flags]                     query a node's metric time series
  %[1]s nodes pressure [flags]                                       show disk, memory and heartbeat age per node
  %[1]s nodes resource-usage [flags]                                 show every node's latest CPU/memory/disk usage, plus a fleet rollup
  %[1]s nodes capacity-forecast <id> [flags]                        project disk/memory usage forward, roughly how many days until full
  %[1]s nodes capacity <node> [flags]                               show disk, inode, memory and swap headroom against thresholds
  %[1]s nodes cleanup <node> --dry-run|--yes [flags]                preview or run the safe cleanup on the control plane node
  %[1]s nodes autopilot status|enable|disable|run [--dry-run]       disk cleanup autopilot for the control plane node
  %[1]s nodes mesh [flags]                                           show this control plane's live WireGuard mesh state and peers
  %[1]s nodes rotate-key <id> [flags]                                rotate a node's WireGuard key (local or remote)
  %[1]s nodes rejoin-mesh <id> [flags]                               force an immediate mesh resync for a peer that looks stuck
  %[1]s nodes baseline [accept] <node> [flags]                          show what changed on a server, or accept it as the baseline
  %[1]s nodes host-key [accept] <node> [flags]                          show the pinned ssh host key and any changed key, or accept it with step-up
  %[1]s nodes reenroll-token <id> [flags]                            mint a one-time token to re-issue a node's agent certificate, shown once
  %[1]s nodes revoke-cert <id> [flags]                               revoke a node's agent certificate and disconnect it
  %[1]s nodes security <id> [--rejected] [flags]                     show how a node's agent is verified: fingerprints, renewal, recent security events
  %[1]s nodes cert renew <id> [flags]                                ask a connected node to renew its agent certificate now
  %[1]s nodes cert drill <id> [flags]                                rotate its certificate end to end and report each step
  %[1]s nodes providers list|set-credential [flags]                  manage cloud provider credentials (hetzner, digitalocean, vultr, linode, hostinger, aws, azure, gcp, oracle)
  %[1]s nodes scale-in --dry-run [flags]                              list idle cloud nodes a scale-in would remove and the monthly saving
  %[1]s nodes provision --provider --region --size --name [flags]    create a server at a cloud provider and enroll it as a node
  %[1]s nodes provisions list|show <id> [flags]                      track a cloud node provision through to enrollment
  %[1]s nodes ssh-provision --host --user (--key-file|--password) --name [flags]   adopt a machine you already have over SSH and enroll it as a node
  %[1]s nodes ssh-provisions list|show <id> [flags]                  track an SSH node provision through to enrollment
  %[1]s nodes topology [flags]                                       whole-mesh summary: nodes, apps, databases, load balancers, connections
  %[1]s nodes traffic [flags]                                        per-domain ingress reachability and TLS status (the Traffic dashboard page)

Run "%[1]s nodes <subcommand> -h" for a subcommand's own flags.
`, prog)
}
