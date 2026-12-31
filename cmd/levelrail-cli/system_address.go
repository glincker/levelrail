package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSystem dispatches "system <verb>".
func runSystem(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, systemUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, systemUsage(prog))
		return exitOK
	case "context":
		return runSystemContext(prog, args[1:], stdout, stderr, lookupEnv)
	case "mac-readiness":
		return runSystemMacReadiness(prog, args[1:], stdout, stderr, lookupEnv)
	case "unraid":
		return runSystemUnraid(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "truenas":
		return runSystemTrueNAS(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "proxmox":
		return runSystemProxmox(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "outages":
		return runSystemOutages(prog, args[1:], stdout, stderr, lookupEnv)
	case "syslog":
		return runSystemSyslog(prog, args[1:], stdout, stderr, lookupEnv)
	case "wallboards":
		return runSystemWallboards(prog, args[1:], stdout, stderr, lookupEnv)
	case "provider-status":
		return runSystemProviderStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "mqtt":
		return runSystemMQTT(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "ups":
		return runSystemUPS(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "address":
		return runSystemAddress(prog, args[1:], stdout, stderr, lookupEnv)
	case "mirrors":
		return runSystemMirrors(prog, args[1:], stdout, stderr, lookupEnv)
	case "endpoints":
		return runSystemEndpoints(prog, args[1:], stdout, stderr, lookupEnv)
	case "engine":
		return runSystemEngine(prog, args[1:], stdout, stderr, lookupEnv)
	case "mode-suggestion":
		return runSystemModeSuggestion(prog, args[1:], stdout, stderr, lookupEnv)
	case "restart":
		return runSystemRestart(prog, args[1:], stdout, stderr, lookupEnv)
	case "health":
		return runSystemHealth(prog, args[1:], stdout, stderr, lookupEnv)
	case "integrity":
		return runSystemIntegrity(prog, args[1:], stdout, stderr, lookupEnv)
	case "networks":
		return runSystemNetworks(prog, args[1:], stdout, stderr, lookupEnv)
	case "db-space":
		return runSystemDBSpace(prog, args[1:], stdout, stderr, lookupEnv)
	case "slow-statements":
		return runSystemSlowStatements(prog, args[1:], stdout, stderr, lookupEnv)
	case "processes":
		return runSystemProcesses(prog, args[1:], stdout, stderr, lookupEnv)
	case "events":
		return runSystemEvents(prog, args[1:], stdout, stderr, lookupEnv)
	case "host-facts":
		return runSystemHostFacts(prog, args[1:], stdout, stderr, lookupEnv)
	case "disk":
		if len(args) > 1 && args[1] == "folders" {
			return runSystemDiskFolders(prog, args[2:], stdout, stderr, lookupEnv)
		}
		return runSystemDiskHistory(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown system subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, systemUsage(prog))
		return exitUsage
	}
}

func systemUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s system address [--domain NAME] [flags]   show this server's public IPv4 and IPv6
  %[1]s system address --ipv4 IP [--ipv6 IP]     override the detected addresses
  %[1]s system address --clear                   go back to detection
  %[1]s system context                            what this token can see: apps, databases, problems, freezes
  %[1]s system mac-readiness                      does a Mac server come back after a power cut
  %[1]s system unraid                             array, parity and shares of the connected Unraid
  %[1]s system truenas                            pools, disks and alerts of the connected TrueNAS
  %[1]s system proxmox                            VMs and containers of the connected Proxmox
  %[1]s system mqtt [--publish]                   state published for Home Assistant
  %[1]s system ups [--restore]                    battery state from the NUT server
  %[1]s system mirrors                            check each fallback mirror and which ones lag
  %[1]s system endpoints                          list this server's well known URLs
  %[1]s system engine                             which decision engine is in charge
  %[1]s system mode-suggestion                    where this instance appears to run, from local facts
  %[1]s system restart [--wait] [--yes]          restart the control plane process
  %[1]s system restart status                    show the restart state and boot id
  %[1]s system events [--app NAME] [--node ID]    tail docker container events
  %[1]s system health [--fix ID]                 show control plane saturation, optionally apply a fix
  %[1]s system integrity [--check [--full]]      database integrity state and restorable snapshots
  %[1]s system integrity --restore NAME|latest   stage a verified snapshot for the next start
  %[1]s system db-space [compact [--force]]      database size report, explicit compaction
  %[1]s system slow-statements                   slowest control plane database statements
  %[1]s system processes                         largest processes on the control plane host
  %[1]s system host-facts                        failed services, connection tracking use, zombie processes
  %[1]s system disk folders [--path DIR]         biggest folders on the server disk
  %[1]s system networks [--orphans]             list app networks, owners and pool usage
  %[1]s system networks prune --dry-run|--yes    remove orphaned, empty app networks
  %[1]s system disk history [--days N]           disk use over time and a days-until-full forecast

With --domain, also prints the exact DNS records to create for that name.
`, prog)
}

func runSystemAddress(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system address", "print the server address as JSON", stderr)
	var domain, ipv4, ipv6 string
	var clearOverride bool
	fs.StringVar(&domain, "domain", "", "a hostname to print the DNS records for")
	fs.StringVar(&ipv4, "ipv4", "", "override the public IPv4 address")
	fs.StringVar(&ipv6, "ipv6", "", "override the public IPv6 address")
	fs.BoolVar(&clearOverride, "clear", false, "remove the override and use detection again")
	setUsage(fs, stderr, systemUsage(prog)+"\nFlags:\n")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if clearOverride && (ipv4 != "" || ipv6 != "") {
		return usageError(stderr, prog, "--clear cannot be combined with --ipv4 or --ipv6")
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if clearOverride || ipv4 != "" || ipv6 != "" {
		if _, err := client.SetServerAddress(ctx, apiclient.ServerAddressPair{IPv4: ipv4, IPv6: ipv6}); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("set server address: %w", err))
		}
	}
	addr, err := client.GetServerAddress(ctx, domain)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get server address: %w", err))
	}
	return writeResult(stdout, stderr, of, addr, func() { printServerAddress(stdout, addr) })
}

func printServerAddress(out io.Writer, a apiclient.ServerAddress) {
	show := func(v string) string {
		if v == "" {
			return "(none)"
		}
		return v
	}
	_, _ = fmt.Fprintf(out, "IPv4:   %s\nIPv6:   %s\nsource: %s\n", show(a.IPv4), show(a.IPv6), a.Source)
	if a.Override.IPv4 != "" || a.Override.IPv6 != "" {
		_, _ = fmt.Fprintf(out, "detected: %s %s\n", show(a.Detected.IPv4), show(a.Detected.IPv6))
	}
	if a.BehindNAT {
		_, _ = fmt.Fprintln(out, "note: the public IPv4 is not on a local interface, so this server is behind NAT or a cloud 1:1 mapping; forward ports 80 and 443")
	}
	if a.TLSTerminatedUpstream {
		_, _ = fmt.Fprintln(out, "note: TLS is terminated by a proxy in front; point DNS at that proxy, not at this server")
	}
	if a.Domain != "" {
		printDNSRecords(out, a)
	}
}
