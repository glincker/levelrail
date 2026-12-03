package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
)

const (
	envPortChangeTimeout     = "APP_LOCAL_PORT_CHANGE_TIMEOUT"
	defaultPortChangeTimeout = 5 * time.Minute
)

const restartWarning = "Levelrail restarts now: the dashboard and every app running in it are unavailable for a short time."

var errUnconfirmed = errors.New("nothing changed: confirm the restart (re-run with --yes in a script)")

// portChange is the outcome of `ports set`.
type portChange struct {
	Runtime   string `json:"runtime"`
	Saved     bool   `json:"saved"`
	Restarted bool   `json:"restarted"`
	Restored  bool   `json:"restored"`
	// Healthy is meaningful after a restart: the dashboard answered.
	Healthy   bool   `json:"healthy"`
	Dashboard int    `json:"dashboard"`
	HTTP      int    `json:"http"`
	HTTPS     int    `json:"https,omitempty"`
	Message   string `json:"message"`
}

func confirmPortRestart(in io.Reader, w io.Writer, yes bool, extra string) error {
	// ref: bc52ad73a56c
	_, _ = fmt.Fprintln(w, restartWarning+extra)
	if yes {
		return nil
	}
	if in == nil {
		return errUnconfirmed
	}
	_, _ = fmt.Fprint(w, "Continue? [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return errUnconfirmed
	}
	return nil
}

// refuseUnusable fails before anything is saved when a new port cannot be taken.
func refuseUnusable(ctx context.Context, env localmode.PortEnv, role string, port int) error {
	st := env.Check(ctx, port)
	if st.Usable() {
		return nil
	}
	why, _ := env.Explain(ctx, port, st)
	hint := ""
	if next, err := localmode.PlanPorts(ctx, env, []localmode.RoleSpec{{Role: role, Requested: port, ScanFrom: port + 1}}); err == nil {
		hint = fmt.Sprintf(" (port %d is available)", next[0].Recommended)
	}
	return fmt.Errorf("%s: %s%s; nothing was changed", strings.ToLower(localmode.RoleLabel(role)), why, hint)
}

func runPortsSet(ctx context.Context, prog string, f portFlags, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	progress := stdout
	if f.jsonOut {
		progress = stderr
	}
	in := hostPorts.input(progress)
	var res portChange
	var err error
	if f.runtime == runtimeVM {
		var e *vmEnv
		if e, err = hostPorts.vm(lookupEnv); err == nil {
			res, err = e.changePorts(ctx, f, in, progress, lookupEnv)
		}
	} else {
		res, err = hostPorts.changeDevPorts(ctx, f, in, progress, lookupEnv)
	}
	res.Runtime = f.runtime
	if err != nil {
		res.Message = err.Error()
	}
	if f.jsonOut {
		if werr := writeJSONValue(stdout, res); werr != nil {
			err = errors.Join(err, werr)
		}
	} else if err == nil {
		_, _ = fmt.Fprintln(stdout, res.Message)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s ports set: %v\n", prog, err)
		if errors.Is(err, errUnconfirmed) {
			return exitUsage
		}
		return exitValidation
	}
	return exitOK
}

// restart stops the VM and starts it on exactly the stored ports, returning once the dashboard is healthy.
func (e *vmEnv) restart(ctx context.Context, w io.Writer, lookupEnv vmruntime.Lookup) error {
	e.strictPorts = true
	defer func() { e.strictPorts = false }()
	if err := e.stop(ctx, w); err != nil {
		return fmt.Errorf("stop: %w", err)
	}
	return e.start(ctx, "", false, w, lookupEnv)
}

func (e *vmEnv) changePorts(ctx context.Context, f portFlags, in io.Reader, w io.Writer, lookupEnv vmruntime.Lookup) (portChange, error) {
	var res portChange
	release, err := e.beginOperation("ports")
	if err != nil {
		return res, err
	}
	defer release()
	s, err := e.load()
	if err != nil {
		return res, err
	}
	if err := e.checkLimaHome(); err != nil {
		return res, err
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return res, err
	}
	running := inst != nil && inst.Status == "Running"
	// What works now is the rollback target: the applied ports of a running VM, else the stored ones.
	old := s
	var owned []int
	if running && s.Applied != nil {
		old.DashboardPort, old.IngressPort = s.Applied.DashboardPort, s.Applied.IngressPort
		owned = []int{old.DashboardPort, old.IngressPort}
	}
	next := s
	if f.dashboard > 0 {
		next.DashboardPort = f.dashboard
	}
	if f.http > 0 {
		next.IngressPort = f.http
	}
	res.Dashboard, res.HTTP = old.DashboardPort, old.IngressPort
	same := func(a, b vmruntime.Settings) bool {
		return a.DashboardPort == b.DashboardPort && a.IngressPort == b.IngressPort
	}
	if same(next, s) && same(next, old) {
		res.Healthy, res.Message = running, "Those ports are already configured; nothing to change."
		return res, nil
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return res, err
	}
	if err := next.Validate(l); err != nil {
		return res, fmt.Errorf("%w; nothing was changed", err)
	}
	env := e.portEnv(owned...)
	for _, c := range []struct {
		role      string
		next, old int
	}{{localmode.RoleDashboard, next.DashboardPort, old.DashboardPort}, {localmode.RoleHTTP, next.IngressPort, old.IngressPort}} {
		if c.next != c.old {
			if err := refuseUnusable(ctx, env, c.role, c.next); err != nil {
				return res, err
			}
		}
	}
	save := func(v vmruntime.Settings) error {
		return e.updateSettings(func(cur *vmruntime.Settings) { cur.DashboardPort, cur.IngressPort = v.DashboardPort, v.IngressPort })
	}
	if !running || same(next, old) {
		if err := save(next); err != nil {
			return res, err
		}
		res.Saved, res.Dashboard, res.HTTP = true, next.DashboardPort, next.IngressPort
		res.Message = fmt.Sprintf("Saved dashboard %d and app HTTP %d.", next.DashboardPort, next.IngressPort)
		if !running {
			res.Message += " They apply at the next start."
		}
		return res, nil
	}
	extra := ""
	if p := slices.DeleteFunc(s.Pending(), func(n string) bool { return n == "dashboard-port" || n == "ingress-port" }); len(p) > 0 {
		extra = " Other waiting changes apply too: " + strings.Join(p, ", ") + "."
	}
	if err := confirmPortRestart(in, w, f.yes, extra); err != nil {
		return res, err
	}
	if err := save(next); err != nil {
		return res, err
	}
	if err := e.stop(ctx, w); err != nil {
		// Nothing restarted, so the old ports stay both configured and live.
		serr := save(old)
		res.Healthy = e.probe(ctx, old.DashboardPort) == nil
		return res, errors.Join(fmt.Errorf("the VM could not be stopped, so the ports were not changed (dashboard healthy: %t): %w", res.Healthy, err), serr)
	}
	res.Restarted = true
	why := e.restart(ctx, w, lookupEnv)
	if why == nil {
		res.Saved, res.Healthy, res.Dashboard, res.HTTP = true, true, next.DashboardPort, next.IngressPort
		res.Message = fmt.Sprintf("Ports changed. Dashboard: %s (app HTTP %d).", vmruntime.DashboardURL(next.DashboardPort), next.IngressPort)
		return res, nil
	}
	_, _ = fmt.Fprintf(w, "The new ports did not work: %v\nRestoring dashboard %d and app HTTP %d...\n", why, old.DashboardPort, old.IngressPort)
	// The failed attempt may have used up the caller's deadline; the restore must still run.
	rctx := context.WithoutCancel(ctx)
	if err := save(old); err != nil {
		return res, fmt.Errorf("the new ports did not work (%w) and the old ones could not be saved again: %w; run `"+cliProg+" vm status`", why, err)
	}
	if rerr := e.restart(rctx, w, lookupEnv); rerr != nil {
		return res, fmt.Errorf("the new ports did not work (%w) and restoring the old ones also failed: %w. Levelrail is not confirmed healthy. The settings hold dashboard %d and app HTTP %d; check `"+cliProg+" vm status`, then run `"+cliProg+" vm stop` and `"+cliProg+" vm start`", why, rerr, old.DashboardPort, old.IngressPort)
	}
	res.Restored, res.Healthy = true, true
	return res, fmt.Errorf("the new ports did not work: %w. The old ports were restored (dashboard %d, app HTTP %d) and the dashboard is healthy again", why, old.DashboardPort, old.IngressPort)
}

func portChangeTimeout(lookupEnv func(string) (string, bool)) (time.Duration, error) {
	raw, _ := lookupEnv(envPortChangeTimeout)
	if raw = strings.TrimSpace(raw); raw == "" {
		return defaultPortChangeTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as 5m, got %q", envPortChangeTimeout, raw)
	}
	return d, nil
}

// changeDevPorts saves new developer mode ports; a running instance moves itself, keeping its terminal and settings.
func (h portHost) changeDevPorts(ctx context.Context, f portFlags, in io.Reader, w io.Writer, lookupEnv func(string) (string, bool)) (portChange, error) {
	var res portChange
	prefs, err := localmode.PortPrefsFromEnv(lookupEnv)
	if err != nil {
		return res, err
	}
	timeout, err := portChangeTimeout(lookupEnv)
	if err != nil {
		return res, err
	}
	cur, exists, running, st, err := h.devCurrent(f.dataDir)
	if err != nil {
		return res, err
	}
	if !exists {
		// Before a first start, ports not named here take what a first start would recommend.
		reports, err := localmode.PlanPorts(ctx, h.devEnv(prefs), prefs.Specs(overlay(prefs.Want, f)))
		if err != nil {
			return res, fmt.Errorf("%w; nothing was changed", err)
		}
		for i, asked := range []int{f.dashboard, f.http, f.https} {
			if asked > 0 && reports[i].Recommended != asked {
				return res, fmt.Errorf("%s: %s; nothing was changed", strings.ToLower(reports[i].Label), reports[i].Reason)
			}
		}
		cur = localmode.Ports{Dashboard: reports[0].Recommended, HTTP: reports[1].Recommended, HTTPS: reports[2].Recommended}
	}
	next := overlay(cur, f)
	fill := func(p localmode.Ports) { res.Dashboard, res.HTTP, res.HTTPS = p.Dashboard, p.HTTP, p.HTTPS }
	fill(cur)
	if exists && next == cur {
		res.Healthy, res.Message = running, "Those ports are already configured; nothing to change."
		return res, nil
	}
	if next.Dashboard == next.HTTP || next.Dashboard == next.HTTPS || next.HTTP == next.HTTPS {
		return res, errors.New("the dashboard, app HTTP and app HTTPS ports must differ; nothing was changed")
	}
	var owned []int
	if running {
		owned = []int{cur.Dashboard, cur.HTTP, cur.HTTPS, cur.Agent}
	}
	env := h.devEnv(prefs, owned...)
	for _, c := range []struct {
		role      string
		next, old int
	}{{localmode.RoleDashboard, next.Dashboard, cur.Dashboard}, {localmode.RoleHTTP, next.HTTP, cur.HTTP}, {localmode.RoleHTTPS, next.HTTPS, cur.HTTPS}} {
		if c.next != c.old {
			if err := refuseUnusable(ctx, env, c.role, c.next); err != nil {
				return res, err
			}
		}
	}
	if next.Agent, err = agentPort(ctx, env, prefs, next); err != nil {
		return res, err
	}
	notes := strings.Join(ingressNotes(runtimeDev, []localmode.RoleReport{
		{Role: localmode.RoleHTTP, Label: localmode.RoleLabel(localmode.RoleHTTP), Recommended: next.HTTP},
		{Role: localmode.RoleHTTPS, Label: localmode.RoleLabel(localmode.RoleHTTPS), Recommended: next.HTTPS},
	}), "\n")
	_, _ = fmt.Fprintln(w, notes)
	if !running {
		if err := os.MkdirAll(f.dataDir, 0o750); err != nil {
			return res, fmt.Errorf("create data directory: %w", err)
		}
		if err := localmode.SavePorts(f.dataDir, next); err != nil {
			return res, err
		}
		fill(next)
		res.Saved = true
		res.Message = fmt.Sprintf("Saved dashboard %d, app HTTP %d and app HTTPS %d. They apply at the next start.", next.Dashboard, next.HTTP, next.HTTPS)
		return res, nil
	}
	if !st.PortChange {
		return res, errors.New("the running instance was started by an older version; stop it with `dev stop`, run `ports set` again, then start it. Nothing was changed")
	}
	if err := confirmPortRestart(in, w, f.yes, ""); err != nil {
		return res, err
	}
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return res, fmt.Errorf("request id: %w", err)
	}
	id := hex.EncodeToString(buf)
	if err := localmode.WritePortRequest(f.dataDir, localmode.PortRequest{ID: id, Ports: next}); err != nil {
		return res, err
	}
	_, _ = fmt.Fprintln(w, "Waiting for the instance to restart...")
	deadline := time.Now().Add(timeout)
	for {
		// Liveness is read first, so a result written just before an exit is still seen.
		alive := h.processAlive(st.PID)
		if r, ok := localmode.ReadPortResult(f.dataDir, id); ok {
			fill(r.Ports)
			res.Restarted, res.Restored, res.Healthy, res.Saved = true, r.Restored, r.Healthy, r.Applied
			switch {
			case r.Applied && r.Healthy:
				res.Message = fmt.Sprintf("Ports changed. Dashboard: %s (app HTTP %d, app HTTPS %d).", localmode.DashboardURL(r.Ports.Dashboard), r.Ports.HTTP, r.Ports.HTTPS)
				return res, nil
			case r.Restored && r.Healthy:
				return res, fmt.Errorf("the new ports did not work: %s. The old ports were restored and the dashboard is healthy again", r.Reason)
			}
			return res, fmt.Errorf("the port change failed and the instance is not running: %s. The saved ports are dashboard %d, app HTTP %d, app HTTPS %d; start it again with `dev`", r.Reason, r.Ports.Dashboard, r.Ports.HTTP, r.Ports.HTTPS)
		}
		if !alive {
			return res, errors.New("the instance stopped during the change; check `dev status` and `ports --runtime dev`, then start it again")
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			if localmode.WithdrawPortRequest(f.dataDir) {
				return res, fmt.Errorf("the instance did not pick up the change within %s; nothing was changed", timeout)
			}
			return res, fmt.Errorf("no answer within %s and the outcome is unknown; check `dev status`", timeout)
		}
		time.Sleep(devReadyPoll)
	}
}

// agentPort keeps the internal agent port when it can, since nobody chooses it.
func agentPort(ctx context.Context, env localmode.PortEnv, prefs localmode.PortPrefs, p localmode.Ports) (int, error) {
	want := p.Agent
	if want == 0 {
		want = prefs.Want.Agent
	}
	r, err := localmode.PlanPorts(ctx, env, []localmode.RoleSpec{{Role: localmode.RoleAgent, Requested: want, ScanFrom: prefs.From.Agent + 1}}, p.Dashboard, p.HTTP, p.HTTPS)
	if err != nil {
		return 0, err
	}
	return r[0].Recommended, nil
}
