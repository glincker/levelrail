package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/neterr"
	"github.com/glincker/levelrail/internal/serverready"
	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
)

const (
	runtimeVM       = "vm"
	runtimeDev      = "dev"
	runtimeMachine  = "machine"
	webHTTPPort     = 80
	webHTTPSPort    = 443
	portAskAttempts = 3
)

// portHost is what port commands read from this machine; tests replace it.
type portHost struct {
	probe  func(ctx context.Context, port int) localmode.PortState
	holder func(ctx context.Context, port int) string
	// input is the answer stream of a person at a terminal, nil for scripts.
	input        func(stdout io.Writer) io.Reader
	vm           func(lookup func(string) (string, bool)) (*vmEnv, error)
	vmSettings   func() (string, error)
	processAlive func(pid int) bool
}

var hostPorts = portHost{
	probe:        hostPortState,
	holder:       serverready.LocalTCPHolderName,
	input:        terminalInput,
	vm:           newVMEnv,
	vmSettings:   vmruntime.DefaultPath,
	processAlive: processAlive,
}

func terminalInput(stdout io.Writer) io.Reader {
	// ref: da75304bc745
	if ciMode || !term.IsTerminal(int(os.Stdin.Fd())) || !stdoutIsTerminal(stdout) { //nolint:gosec // a terminal file descriptor always fits an int
		return nil
	}
	return os.Stdin
}

// hostPortState probes loopback instead of assuming: whether low ports may be bound differs by system.
func hostPortState(ctx context.Context, port int) localmode.PortState {
	p := strconv.Itoa(port)
	loops := []struct{ network, addr string }{{"tcp4", net.JoinHostPort("127.0.0.1", p)}, {"tcp6", net.JoinHostPort("::1", p)}}
	// A bind alone can succeed beside a wildcard listener, so anything that answers counts first.
	for _, l := range loops {
		if loopbackAnswers(ctx, l.network, l.addr) {
			return localmode.PortInUse
		}
	}
	for _, l := range loops {
		ln, err := (&net.ListenConfig{}).Listen(ctx, l.network, l.addr)
		if err == nil {
			_ = ln.Close()
			continue
		}
		if bindDenied(err) || errors.Is(err, syscall.EPERM) {
			return localmode.PortDenied
		}
		if l.network == "tcp6" && !neterr.AddrInUse(err) {
			continue
		}
		return localmode.PortInUse
	}
	return localmode.PortFreeState
}

type portRow struct {
	localmode.RoleReport
	// Current is the port configured now, 0 when nothing is configured.
	Current int `json:"current,omitempty"`
}

type portsReport struct {
	Runtime string    `json:"runtime"`
	Exists  bool      `json:"exists"`
	Running bool      `json:"running"`
	MinPort int       `json:"min_port"`
	Roles   []portRow `json:"roles"`
	Notes   []string  `json:"notes"`
}

type portFlags struct {
	runtime, dataDir       string
	dashboard, http, https int
	yes, jsonOut           bool
}

func portsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s ports [--runtime vm|dev] [--dashboard P] [--http P] [--https P] [--json]
  %[1]s ports set --runtime vm|dev [--dashboard P] [--http P] [--https P] [--yes] [--json]

Shows, for the dashboard and app ingress ports, whether each is free, which program
holds it when that is visible without elevated rights, and a recommended port.
Nothing else on this machine is stopped or changed.

ports set verifies the new ports, saves them and, when the instance is running,
restarts it after you confirm. If the dashboard does not come back healthy, the old
ports are restored and it is restarted again.

Flags:
  --runtime R      vm (managed VM) or dev (developer mode); ports without it checks this machine
  --dashboard P    dashboard port
  --http P         app HTTP ingress port
  --https P        app HTTPS ingress port (developer mode only)
  --data-dir DIR   developer mode data directory (default: per-user, env %[2]s)
  --yes            set: confirm the restart
  --json           print JSON

Seeds (first start only): %[3]s (8080), %[4]s (80), %[5]s (443), %[6]s (8081),
%[7]s (8443), %[8]s (ports searched, 20).
Limit: %[9]s (how long ports set waits for developer mode, default 5m).
`, prog, envDevDataDir, localmode.EnvDashboardPort, localmode.EnvHTTPPort, localmode.EnvHTTPSPort,
		localmode.EnvHTTPFallbackPort, localmode.EnvHTTPSFallbackPort, localmode.EnvPortScan, envPortChangeTimeout)
}

func parsePortFlags(prog string, set bool, args []string, stderr io.Writer) (portFlags, error) {
	var f portFlags
	fs := flag.NewFlagSet(prog+" ports", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&f.runtime, "runtime", "", "vm or dev")
	fs.IntVar(&f.dashboard, "dashboard", 0, "dashboard port")
	fs.IntVar(&f.http, "http", 0, "app HTTP ingress port")
	fs.IntVar(&f.https, "https", 0, "app HTTPS ingress port (developer mode only)")
	fs.StringVar(&f.dataDir, "data-dir", "", "developer mode data directory")
	fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
	if set {
		fs.BoolVar(&f.yes, "yes", false, "confirm the restart")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, portsUsage(prog)) }
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	if fs.NArg() > 0 {
		return f, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	for _, p := range []int{f.dashboard, f.http, f.https} {
		if p < 0 || p > localmode.MaxPort {
			return f, fmt.Errorf("port %d is out of range", p)
		}
	}
	switch f.runtime {
	case "", runtimeVM, runtimeDev:
	default:
		return f, fmt.Errorf("--runtime must be vm or dev, got %q", f.runtime)
	}
	if f.runtime == runtimeVM && f.https != 0 {
		return f, errors.New("the managed VM does not forward app HTTPS, so --https does not apply to it")
	}
	if set && f.runtime == "" {
		return f, errors.New("say which instance with --runtime vm or --runtime dev")
	}
	if set && f.dashboard == 0 && f.http == 0 && f.https == 0 {
		return f, errors.New("nothing to change; pass --dashboard, --http or --https")
	}
	return f, nil
}

func runPorts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	set := len(args) > 0 && args[0] == "set"
	if set {
		args = args[1:]
	}
	f, err := parsePortFlags(prog, set, args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s ports: %v\n", prog, err)
		return exitUsage
	}
	if f.runtime == runtimeVM && !vmExperimental(lookupEnv) {
		_, _ = fmt.Fprintf(stderr, "%s ports: the managed VM is experimental. Enable it with %s=on.\n", prog, vmruntime.EnvExperimental)
		return exitUsage
	}
	if f.runtime != runtimeVM && f.dataDir == "" {
		if f.dataDir, err = defaultDevDataDir(prog, lookupEnv); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s ports: %v\n", prog, err)
			return exitValidation
		}
		if dir, ok := followCustomDevDir(f.dataDir); ok {
			f.dataDir = dir
		}
	}
	ctx := context.Background()
	if set {
		return runPortsSet(ctx, prog, f, stdout, stderr, lookupEnv)
	}
	rep, err := hostPorts.report(ctx, f, lookupEnv)
	if err != nil && len(rep.Roles) == 0 {
		_, _ = fmt.Fprintf(stderr, "%s ports: %v\n", prog, err)
		return exitValidation
	}
	if f.jsonOut {
		if werr := writeJSONValue(stdout, rep); werr != nil {
			_, _ = fmt.Fprintf(stderr, "%s ports: %v\n", prog, werr)
			return exitValidation
		}
	} else {
		printPortsReport(stdout, rep)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s ports: %v\n", prog, err)
		return exitValidation
	}
	return exitOK
}

func (h portHost) devEnv(prefs localmode.PortPrefs, owned ...int) localmode.PortEnv {
	e := localmode.PortEnv{Probe: h.probe, Holder: h.holder, Min: 1, Scan: prefs.Scan, Owned: map[int]bool{}}
	for _, p := range owned {
		e.Owned[p] = true
	}
	return e
}

// devCurrent is what a developer mode instance is configured with, and whether it runs.
func (h portHost) devCurrent(dataDir string) (cur localmode.Ports, exists, running bool, st localmode.State, err error) {
	cur, exists, err = localmode.LoadPorts(dataDir)
	if err != nil {
		return cur, false, false, st, err
	}
	st, ok, err := localmode.ReadState(dataDir)
	if err != nil {
		return cur, false, false, st, err
	}
	running = ok && h.processAlive(st.PID)
	if running && !exists {
		cur = localmode.Ports{Dashboard: urlPort(st.Dashboard), HTTP: st.HTTPPort, HTTPS: st.HTTPSPort}
		exists = true
	}
	return cur, exists, running, st, nil
}

func urlPort(u string) int {
	n, err := strconv.Atoi(u[strings.LastIndex(u, ":")+1:])
	if err != nil {
		return 0
	}
	return n
}

func overlay(base localmode.Ports, f portFlags) localmode.Ports {
	for _, o := range []struct {
		v   int
		dst *int
	}{{f.dashboard, &base.Dashboard}, {f.http, &base.HTTP}, {f.https, &base.HTTPS}} {
		if o.v > 0 {
			*o.dst = o.v
		}
	}
	return base
}

func portRows(reports []localmode.RoleReport, current map[string]int) []portRow {
	rows := make([]portRow, len(reports))
	for i, r := range reports {
		rows[i] = portRow{RoleReport: r, Current: current[r.Role]}
	}
	return rows
}

func (h portHost) report(ctx context.Context, f portFlags, lookupEnv func(string) (string, bool)) (portsReport, error) {
	prefs, err := localmode.PortPrefsFromEnv(lookupEnv)
	if err != nil {
		return portsReport{}, err
	}
	if f.runtime == runtimeVM {
		return h.vmReport(ctx, f, prefs, lookupEnv)
	}
	cur, exists, running, _, err := h.devCurrent(f.dataDir)
	if err != nil {
		return portsReport{}, err
	}
	rep := portsReport{Runtime: runtimeMachine, Running: running, MinPort: 1}
	want, current := prefs.Want, map[string]int{}
	var owned []int
	if running {
		owned = []int{cur.Dashboard, cur.HTTP, cur.HTTPS}
	}
	if f.runtime == runtimeDev {
		rep.Runtime, rep.Exists = runtimeDev, exists
		if exists {
			want = cur
			current = map[string]int{localmode.RoleDashboard: cur.Dashboard, localmode.RoleHTTP: cur.HTTP, localmode.RoleHTTPS: cur.HTTPS}
		}
	}
	want = overlay(want, f)
	reports, perr := localmode.PlanPorts(ctx, h.devEnv(prefs, owned...), prefs.Specs(want))
	rep.Roles = portRows(reports, current)
	rep.Notes = ingressNotes(rep.Runtime, reports)
	if rep.Runtime == runtimeMachine {
		if running {
			rep.Notes = append(rep.Notes, fmt.Sprintf("Developer mode is running here with dashboard %d, app HTTP %d and app HTTPS %d.", cur.Dashboard, cur.HTTP, cur.HTTPS))
		}
		if n := h.vmNote(); n != "" {
			rep.Notes = append(rep.Notes, n)
		}
	}
	return rep, perr
}

// vmNote reads only the settings file, so checking ports never touches the VM.
func (h portHost) vmNote() string {
	path, err := h.vmSettings()
	if err != nil {
		return ""
	}
	s, err := vmruntime.Load(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("The managed VM is configured for dashboard %d and app HTTP %d; while it runs, its own forward holds them. See ports --runtime vm.", s.DashboardPort, s.IngressPort)
}

// ingressNotes says what moving off the standard web ports costs.
func ingressNotes(runtime string, reports []localmode.RoleReport) []string {
	if runtime == runtimeVM {
		return []string{
			fmt.Sprintf("The managed VM forwards the dashboard and app HTTP only, on ports %d and above.", lima.MinHostPort),
			"Automatic HTTPS certificates do not apply to it: apps are reached over plain http on this computer.",
		}
	}
	var moved []string
	for _, r := range reports {
		std := map[string]int{localmode.RoleHTTP: webHTTPPort, localmode.RoleHTTPS: webHTTPSPort}[r.Role]
		if std != 0 && r.Recommended != std {
			moved = append(moved, fmt.Sprintf("%s off %d", r.Label, std))
		}
	}
	notes := []string{"A local instance listens on this computer only and serves apps over plain http."}
	if len(moved) > 0 {
		notes = append(notes, "With "+strings.Join(moved, " and ")+", automatic HTTPS certificates do not apply: certificate authorities only check ports 80 and 443.")
	}
	return notes
}

var portStateText = map[localmode.PortState]string{
	localmode.PortFreeState: "free",
	localmode.PortInUse:     "in use",
	localmode.PortDenied:    "not allowed",
	localmode.PortTooLow:    "too low",
	localmode.PortOwned:     "this instance",
}

func printPortTable(w io.Writer, reports []localmode.RoleReport) {
	_, _ = fmt.Fprintf(w, "  %-10s %-9s %-14s %-20s %s\n", "ROLE", "REQUESTED", "STATUS", "HELD BY", "RECOMMENDED")
	for _, r := range reports {
		holder, rec := r.Holder, "none found"
		switch {
		case holder == "" && r.State == localmode.PortInUse:
			holder = "unknown"
		case holder == "":
			holder = "-"
		}
		if r.Recommended > 0 {
			rec = strconv.Itoa(r.Recommended)
		}
		_, _ = fmt.Fprintf(w, "  %-10s %-9d %-14s %-20s %s\n", r.Label, r.Requested, portStateText[r.State], holder, rec)
	}
	for _, r := range reports {
		if r.Recommended != r.Requested {
			_, _ = fmt.Fprintf(w, "  %s: %s.\n", r.Label, r.Reason)
		}
	}
}

func printPortsReport(w io.Writer, rep portsReport) {
	title := map[string]string{runtimeMachine: "this machine", runtimeVM: "the managed VM", runtimeDev: "developer mode"}[rep.Runtime]
	_, _ = fmt.Fprintf(w, "Ports for %s:\n", title)
	printPortTable(w, rolesOf(rep.Roles))
	for _, n := range rep.Notes {
		_, _ = fmt.Fprintln(w, n)
	}
}

func rolesOf(rows []portRow) []localmode.RoleReport {
	out := make([]localmode.RoleReport, len(rows))
	for i, r := range rows {
		out[i] = r.RoleReport
	}
	return out
}

// askPorts lets a person keep each recommendation or type another port; nothing unusable is accepted.
func askPorts(ctx context.Context, in io.Reader, w io.Writer, env localmode.PortEnv, reports []localmode.RoleReport) (map[string]int, error) {
	br := bufio.NewReader(in)
	chosen, taken := map[string]int{}, map[int]string{}
	for i, r := range reports {
		def := r.Recommended
		if _, dup := taken[def]; dup || def == 0 {
			var reserved []int
			for p := range taken {
				reserved = append(reserved, p)
			}
			next, err := localmode.PlanPorts(ctx, env, []localmode.RoleSpec{{Role: r.Role, Requested: r.Requested, ScanFrom: max(r.Recommended, r.Requested) + 1}}, reserved...)
			if err != nil {
				return nil, err
			}
			def = next[0].Recommended
		}
		for attempt := 0; ; attempt++ {
			if attempt == portAskAttempts {
				return nil, fmt.Errorf("no usable %s port entered", strings.ToLower(reports[i].Label))
			}
			_, _ = fmt.Fprintf(w, "%s port, Enter for %d: ", r.Label, def)
			line, rerr := br.ReadString('\n')
			line = strings.TrimSpace(line)
			if line == "" {
				if rerr != nil {
					_, _ = fmt.Fprintln(w)
				}
				line = strconv.Itoa(def)
			}
			p, err := strconv.Atoi(line)
			if err != nil || p < 1 || p > localmode.MaxPort {
				_, _ = fmt.Fprintf(w, "  %q is not a port number.\n", line)
				continue
			}
			if other, dup := taken[p]; dup {
				_, _ = fmt.Fprintf(w, "  port %d is already chosen for %s.\n", p, other)
				continue
			}
			if st := env.Check(ctx, p); !st.Usable() {
				why, _ := env.Explain(ctx, p, st)
				_, _ = fmt.Fprintf(w, "  %s.\n", why)
				continue
			}
			chosen[r.Role], taken[p] = p, strings.ToLower(r.Label)
			break
		}
	}
	return chosen, nil
}
