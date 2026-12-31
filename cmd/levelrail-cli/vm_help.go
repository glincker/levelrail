package main

import (
	"fmt"
	"io"
	"strings"
)

// vmShortUsage is what `vm --help` prints. The app's check-cli-verbs.sh reads it, so every verb and
// `vm set` key stays on a line that starts with "vm".
const vmShortUsage = `Usage: %[1]s vm <command>   (Levelrail in a private Linux VM on this Mac)

Setup:
  %[1]s vm init            create the VM and start it
  %[1]s vm recreate        delete a half set up VM and create it again
  %[1]s vm lima status|install   download the pinned Lima when there is no limactl
  %[1]s vm autostart on|off|status   start the VM when you log in

Daily use:
  %[1]s vm start           start the VM
  %[1]s vm stop            stop the VM
  %[1]s vm restart         stop and start; applies saved settings
  %[1]s vm status          what runs, and what is waiting
  %[1]s vm open            open the dashboard in a browser
  %[1]s vm login           save a token for this Mac as profile "this-mac"
  %[1]s vm logs            server log
  %[1]s vm top             what in the VM uses the processor and memory
  %[1]s vm set <memory|cpus|disk|dashboard-port|ingress-port|shares-max|isolation-recheck|docker-socket|private-hosts-max|proxy|no-proxy|ca-file|time-machine|package-mirror> <value>
  %[1]s vm share add|rm|list   read-only folders from this Mac
  %[1]s vm docker-context  use the VM's engine with docker on this Mac

Repair:
  %[1]s vm upgrade         install the server matching this CLI
  %[1]s vm recover         after an upgrade that did not finish
  %[1]s vm recheck         run the isolation check now
  %[1]s vm reclaim         give disk space back to this Mac
  %[1]s vm clean           remove unused downloads
  %[1]s vm speed           time the same jobs on the Mac and in the VM
  %[1]s vm os-updates status   waiting security updates
  %[1]s vm reset-password      a new password for a forgotten one
  %[1]s vm export          save the database and secrets to a file
  %[1]s vm import          restore such a file
  %[1]s vm reset           delete the VM, keep settings on request
  %[1]s vm uninstall       delete the VM and all its data
  %[1]s vm destroy         same as uninstall
  %[1]s vm shell           a shell inside the VM (-- CMD runs one command)
  %[1]s vm token           check or exchange the desktop token
  %[1]s vm watch           recheck on an interval (vm start runs it)

Work network:
  %[1]s vm egress add|rm|list|refresh|test   private hosts the VM may reach
  %[1]s vm config export|apply   share these settings with colleagues

%[1]s vm <command> --help shows one command and its flags. %[1]s vm help all shows everything.
`

const vmUsage = `Usage:
  %[1]s vm init [--memory MiB] [--cpus N] [--disk GiB] [--dashboard-port P] [--ingress-port P] [--control-plane-bin PATH] [--no-start] [--print-password] [--yes]
  (without a limactl, init on a terminal asks to download the pinned Lima; --yes does not ask)
  %[1]s vm start [--control-plane-bin PATH] [--allow-downgrade] [--allow-low-disk]   (also finishes a setup that was cut off)
  %[1]s vm recreate [--yes] [--control-plane-bin PATH]   (delete a half set up VM and create it again)
  %[1]s vm stop [--force]
  %[1]s vm autostart <on|off|status>   (start the VM when you log in)
  %[1]s vm restart [--force] [--control-plane-bin PATH] [--allow-downgrade] [--allow-low-disk]   (stop and start; applies saved settings)
  %[1]s vm status [--json]
  %[1]s vm open [--json]   (open the dashboard in a browser)
  %[1]s vm top [--json]   (what in the VM uses the processor and memory)
  %[1]s vm speed [--json]   (the same small jobs timed on the Mac and in the VM)
  %[1]s vm os-updates status [--json]   (waiting security updates; changes nothing)
  %[1]s vm reset-password [--user NAME] [--yes]   (temporary password, shown once on a terminal)
  %[1]s vm clean [--yes] [--json]   (list unused downloads; --yes removes them)
  (init, start and recreate take --json: one progress object per line, then a result with a fixed code)
  %[1]s vm logs [--lines N] [--follow] [--since 10m] [--errors] [--unit server|engine]   (server log, or the saved copy while the VM is stopped; env APP_VM_LOG_LINES, default 200)
  %[1]s vm reclaim [--json]   (give the Mac back the disk space the VM no longer uses)
  %[1]s vm lima status|install   (download the pinned Lima when there is no limactl; see vm lima --help)
  %[1]s vm shell [-- CMD ARGS...]   (a guest shell or one command; the VM user has passwordless sudo, the VM is the boundary)
  %[1]s vm set <memory|cpus|disk|dashboard-port|ingress-port|shares-max|isolation-recheck> <value>
  (check and change ports with a restart and automatic restore: %[1]s ports, %[1]s ports set --runtime vm)
  %[1]s vm set docker-socket <on|off>   (off by default; ISOLATION IS REDUCED while on)
  %[1]s vm set private-hosts-max <N>
  %[1]s vm set proxy <http://host:port|-|off>   (- reads the URL from standard input, needed when it has a password)
  %[1]s vm set no-proxy <host,.domain,range|off>
  %[1]s vm set ca-file <PEM file|off>   (company root certificates the VM should trust)
  %[1]s vm config export <file>   (write this Mac's network and size settings for colleagues; no password or token)
  %[1]s vm config apply [--yes] [--sha256 SUM] <file>   (shows every change and asks first)
  %[1]s vm egress add <host:port>   (let the VM reach one private host; everything else private stays blocked)
  %[1]s vm egress rm <host:port>
  %[1]s vm egress refresh   (look the names up again and take over changed addresses)
  %[1]s vm egress list [--json]
  %[1]s vm egress test <host:port> [--json]   (does the host answer from this Mac and from the VM)
  %[1]s vm set package-mirror <https url|off>   (Ubuntu package mirror for the guest; security updates still come from Ubuntu)
  %[1]s vm set time-machine <include|exclude|status>   (keep the VM disk out of Time Machine)
  %[1]s vm docker-context [--apply]
  %[1]s vm recheck   (run the isolation check now; a failure stops the VM)
  %[1]s vm watch     (recheck on the interval while host Docker access is on or a private host is open; vm start runs it)
  %[1]s vm share add <folder> [--guest-path /mnt/shares/NAME]
  %[1]s vm share rm <host folder|guest path>
  %[1]s vm share list [--json]
  %[1]s vm export [--with-data] [--yes] [--encrypt AGE_RECIPIENT] <file>   (--with-data adds app volumes and databases, stops apps briefly)
  %[1]s vm import [--yes] [--sha256 SUM] [--identity KEYFILE] <archive>   (restore an archive made by vm export; asks first)
  %[1]s vm upgrade [--version TAG | --control-plane-bin PATH] [--allow-downgrade]   (default: download and verify the release matching this CLI)
  %[1]s vm recover [--restore --yes | --keep] [--json]   (after an upgrade that did not finish; no flag only shows the state)
  %[1]s vm reset --yes [--keep-credentials]
  %[1]s vm uninstall --yes
  %[1]s vm destroy --yes   (same as uninstall: deletes the VM and all its data)
  %[1]s vm token (--check | --exchange --cookie-jar PATH) [--json]
  %[1]s vm login [--json]   (save a short lived API token for this Mac as profile "this-mac")

The first boot installs packages and may take long: it gets APP_VM_FIRST_BOOT_TIMEOUT (20m) and
keeps waiting while the guest shows progress, up to APP_VM_FIRST_BOOT_MAX (45m). A VM whose setup
failed APP_VM_SETUP_ATTEMPTS (3) times should be recreated. Later starts use APP_VM_BOOT_TIMEOUT.
In every case a VM that has not passed the isolation check when its window ends is stopped.

One of init, start, recreate, stop, restart, upgrade, recover, export, reset, uninstall and ports set runs at a time. A second
one is refused and changes nothing; only vm stop --force interrupts the first.

A new VM has no account: open the printed registration link (shown on a terminal; run vm start
again to reprint it) and create the admin. Headless: set APP_ADMIN_PASSWORD (and optionally
APP_ADMIN_USERNAME, default admin) at vm init to create the admin without registering.

Runs Levelrail in a private Linux VM with no host folders mounted unless you share one (macOS, beta).
Shared folders are opt in, always read-only and apply on the next start.
On by default on macOS; APP_VM_ENABLED=off turns these commands off. Settings live in a host file;
env only seeds it at init.

Before creating a VM, init and recreate check this Mac: Apple silicon, macOS APP_MACOS_MIN_VERSION
(13) or newer, hypervisor support, APP_VM_PREFLIGHT_MIN_FREE_GIB (10) of free disk and
APP_VM_PREFLIGHT_MIN_MEMORY_GIB (8) of memory. APP_VM_ALLOW_INTEL=on tries an Intel Mac (untested).
start and restart warn below APP_VM_START_WARN_FREE_GIB (10) of free disk and refuse below
APP_VM_START_MIN_FREE_GIB (3) unless you pass --allow-low-disk.

Work network: the VM reaches no private address until you name one with vm egress add. An entry is one
exact host and TCP port. Names are looked up on this computer when added and pinned, so a later DNS
change opens nothing until vm egress refresh. Loopback, link local, cloud metadata and this
computer's own addresses are always refused. If an open address later becomes one of this computer's,
the VM is cut off from it within isolation-recheck seconds. Egress changes apply at once; the proxy, no-proxy and
CA apply on the next start, before the first download on a new VM. A proxy with a private address is
opened by setting it, and apps can then reach whatever the proxy allows. HTTP_PROXY and similar
variables on this computer are never copied into the VM. These settings live on this computer only:
the dashboard and API inside the VM cannot change them.

Host Docker access (docker-socket on) gives the docker command on this Mac the VM's engine through
a private unix socket. Isolation is reduced while it is on: containers started that way skip
Levelrail's deploy rules, and a privileged one can read VM data and remove the firewall that keeps
the VM off this Mac and your network. The host rechecks isolation every isolation-recheck seconds
(60 to 3600, default 300) and stops the VM on failure; a privileged container can still fake the
result. docker-context never changes your current docker context.

Flags:
  --memory MiB             VM memory (env APP_VM_MEMORY_MIB, default 3072)
  --cpus N                 VM CPUs (env APP_VM_CPUS, default 2)
  --disk GiB               VM disk (env APP_VM_DISK_GIB, default 30)
  --dashboard-port P       host loopback dashboard port (env APP_VM_DASHBOARD_PORT, default: first free)
  --ingress-port P         host loopback app ingress port (env APP_VM_INGRESS_PORT, default: first free)
  --control-plane-bin PATH linux control plane binary to copy into the guest (default: the signed release)
  --no-start               init: create the VM but do not boot it
  --force                  stop, restart: stop even while another operation is in progress
  --print-password         init: deprecated, prints the registration link even when not on a terminal
  --json                   status, login, recover: print JSON

  --restore                recover: put the backup back (needs --yes)
  --keep                   recover: keep what runs now if it passes the checks
  --allow-downgrade        start, restart, upgrade: install even if older than the guest, or a version is unreadable
  --apply                  docker-context: create the "levelrail" context with the docker on PATH
  --encrypt RECIPIENT      export: encrypt with an age X25519 public key (age1...)
  --yes                    reset, uninstall, destroy: confirm the deletion listed first
  --keep-credentials       reset: keep the first-admin credentials file
  --cookie-jar PATH        token --exchange: write the session cookie here (mode 0600)

An export archive holds the control plane database and its secrets. Keep it private; without
--encrypt it is clear text. The token is never printed: --check tests it, --exchange uses it.

Limits: APP_VM_SHARES_MAX (8, stored in the settings file, at most 32).
vm login saves a token with read, write and deploy, plus database tunnels and database user
creation; it cannot change or delete an existing database. It lasts APP_VM_LOGIN_TTL_DAYS days
(default 1, which is 24h, at most APP_VM_LOGIN_TTL_MAX_DAYS, 30) and replaces this Mac's earlier
one. The token is never printed, and is sent only while the VM forward holds the dashboard port.

Seeds: APP_VM_DOCKER_SOCKET (off), APP_VM_ISOLATION_RECHECK_SEC (300), read at vm init only.
Seeds: APP_VM_PRIVATE_HOSTS (host:port, comma separated), APP_VM_PRIVATE_HOSTS_MAX (16, at most 64),
APP_VM_PROXY, APP_VM_NO_PROXY, APP_VM_CA_FILE, read at the first vm init only.
Limits: APP_VM_GUEST_STEP_TIMEOUT (15m) bounds one guest step of vm upgrade and vm recover.
Limits: APP_VM_UPGRADE_HEALTH_TIMEOUT (5m, stored in the settings file), APP_VM_SOCKET_PATH_MAX (104).
Limits: APP_VM_WATCH_LIST_ERRORS (3, stored in the settings file): failed VM listings in a row before
the watcher stops a VM with host Docker access on.
Limits: APP_VM_MEMORY_MAX_PERCENT (50), APP_VM_MEMORY_MIN_MIB (2048), APP_VM_BOOT_TIMEOUT (180s).
Limits: APP_VM_FIRST_BOOT_TIMEOUT (20m), APP_VM_FIRST_BOOT_MAX (45m), APP_VM_FIRST_BOOT_STALL (5m),
APP_VM_SETUP_ATTEMPTS (3), all stored in the settings file at init.
`

// vmCommandHelp is the lines of the long text about one command, with their continuation lines.
func vmCommandHelp(prog, cmd string) string {
	// ref: 28c4ef856289
	var out []string
	keep := false
	for _, line := range strings.Split(fmt.Sprintf(vmUsage, prog), "\n") {
		if rest, ok := strings.CutPrefix(line, "  "+prog+" vm "); ok {
			word, _, _ := strings.Cut(rest, " ")
			keep = word == cmd || strings.HasPrefix(word, cmd+"|")
		} else if !strings.HasPrefix(line, "  (") && !strings.HasPrefix(line, "   ") {
			keep = false
		}
		if keep {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// printVMHelp answers `vm`, `vm help [all|command]` and `vm <command> --help` without needing limactl.
// It reports false when args are a command to run.
func printVMHelp(prog string, args []string, stdout io.Writer) bool {
	var cmd string
	switch {
	case len(args) == 0 || (len(args) == 1 && (args[0] == "-h" || args[0] == "--help")) || (args[0] == "help" && len(args) == 1):
	case args[0] == "help" && args[1] == "all":
		_, _ = fmt.Fprintf(stdout, vmUsage, prog)
		return true
	case args[0] == "help" || args[0] == "-h" || args[0] == "--help":
		cmd = args[1]
	// lima has its own help.
	case args[0] != "lima" && vmWantsHelp(args[1:]):
		cmd = args[0]
	default:
		return false
	}
	lines := ""
	if cmd != "" {
		lines = vmCommandHelp(prog, cmd)
	}
	if lines == "" {
		_, _ = fmt.Fprintf(stdout, vmShortUsage, prog)
		return true
	}
	_, _ = fmt.Fprintf(stdout, "Usage:\n%s\n\n", lines)
	// The flag set prints the flags itself. A command without any gets no empty heading.
	var flags strings.Builder
	_, _, _ = parseVMFlags(prog, cmd, []string{"-h"}, &flags)
	if strings.Contains(flags.String(), "\n  -") {
		_, _ = io.WriteString(stdout, flags.String())
	}
	return true
}

func vmWantsHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}
