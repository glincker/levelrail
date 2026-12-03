package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
)

// startPorts decides what a start listens on: flags are binding, saved ports are kept
// while usable, and a first start shows the findings and lets a person choose.
func (h portHost) startPorts(ctx context.Context, o devOptions, stdout io.Writer, lookupEnv func(string) (string, bool)) (localmode.Ports, error) {
	// ref: ae17a29c2f40
	var out localmode.Ports
	prefs, err := localmode.PortPrefsFromEnv(lookupEnv)
	if err != nil {
		return out, err
	}
	saved, ok, err := localmode.LoadPorts(o.dataDir)
	if err != nil {
		return out, err
	}
	want := prefs.Want
	if ok {
		want = saved
	}
	flags := portFlags{dashboard: o.port, http: o.httpPort, https: o.httpsPort}
	env := h.devEnv(prefs)
	reports, err := localmode.PlanPorts(ctx, env, prefs.Specs(overlay(want, flags)))
	if err != nil {
		return out, err
	}
	changed := false
	for i, c := range []struct {
		flag  string
		asked int
	}{{"--port", o.port}, {"--http-port", o.httpPort}, {"--https-port", o.httpsPort}} {
		r := reports[i]
		if r.Recommended != r.Requested {
			changed = true
			if c.asked > 0 {
				return out, fmt.Errorf("%s: %s; pick another with %s (recommended %d)", strings.ToLower(r.Label), r.Reason, c.flag, r.Recommended)
			}
		}
	}
	chosen := map[string]int{}
	for _, r := range reports {
		chosen[r.Role] = r.Recommended
	}
	if !ok || changed {
		_, _ = fmt.Fprintln(stdout, "Ports for developer mode:")
		printPortTable(stdout, reports)
		if in := h.input(stdout); !ok && in != nil && flags == (portFlags{}) {
			if chosen, err = askPorts(ctx, in, stdout, env, reports); err != nil {
				return out, err
			}
		}
	}
	out = localmode.Ports{Dashboard: chosen[localmode.RoleDashboard], HTTP: chosen[localmode.RoleHTTP], HTTPS: chosen[localmode.RoleHTTPS], Agent: saved.Agent}
	if out.Agent, err = agentPort(ctx, env, prefs, out); err != nil {
		return out, err
	}
	if !ok || changed {
		_, _ = fmt.Fprintf(stdout, "Using dashboard %d, app HTTP %d and app HTTPS %d.\n", out.Dashboard, out.HTTP, out.HTTPS)
		for _, n := range ingressNotes(runtimeDev, []localmode.RoleReport{
			{Role: localmode.RoleHTTP, Label: localmode.RoleLabel(localmode.RoleHTTP), Recommended: out.HTTP},
			{Role: localmode.RoleHTTPS, Label: localmode.RoleLabel(localmode.RoleHTTPS), Recommended: out.HTTPS},
		}) {
			_, _ = fmt.Fprintln(stdout, n)
		}
	}
	return out, nil
}

// portSwitch is a port change the supervisor is carrying out.
type portSwitch struct {
	id        string
	old, next localmode.Ports
	why       string
	reverting bool
}

// applySwitch runs between two control plane runs, once the old one released its ports.
func (s *devSupervisor) applySwitch(ctx context.Context) {
	sw := s.change
	if sw == nil || sw.reverting {
		return
	}
	var why []string
	env := localmode.PortEnv{Probe: s.probe, Holder: hostPorts.holder, Min: 1}
	for _, p := range []int{sw.next.Dashboard, sw.next.HTTP, sw.next.HTTPS, sw.next.Agent} {
		if st := env.Check(ctx, p); !st.Usable() {
			reason, _ := env.Explain(ctx, p, st)
			why = append(why, reason)
		}
	}
	if len(why) > 0 {
		sw.reverting, sw.why = true, strings.Join(why, "; ")
		_, _ = fmt.Fprintf(s.stdout, "cannot move ports: %s; keeping the old ones\n", sw.why)
		return
	}
	s.ports = sw.next
	_, _ = fmt.Fprintf(s.stdout, "moving to dashboard %d, app HTTP %d, app HTTPS %d\n", s.ports.Dashboard, s.ports.HTTP, s.ports.HTTPS)
}

// switchFailed handles a control plane that did not become ready during a change; true means run the old ports again.
func (s *devSupervisor) switchFailed(cause error) bool {
	sw := s.change
	if sw == nil {
		return false
	}
	if !sw.reverting {
		sw.reverting, sw.why = true, cause.Error()
		s.ports = sw.old
		_, _ = fmt.Fprintf(s.stdout, "the new ports did not work (%v); restoring the old ones\n", cause)
		return true
	}
	s.finishSwitch(false, fmt.Sprintf("%s; restoring the old ports also failed: %v", sw.why, cause))
	return false
}

// finishSwitch answers the waiting command.
func (s *devSupervisor) finishSwitch(healthy bool, failure string) {
	sw := s.change
	if sw == nil {
		return
	}
	s.change = nil
	r := localmode.PortResult{ID: sw.id, Applied: healthy && !sw.reverting, Restored: healthy && sw.reverting, Healthy: healthy, Reason: sw.why, Ports: s.ports}
	if failure != "" {
		r.Reason = failure
	}
	if err := localmode.WritePortResult(s.opts.dataDir, r); err != nil {
		_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
	}
}

// stopChild asks the control plane to shut down and kills it when it does not.
func stopChild(cmd *exec.Cmd, exited <-chan struct{}) {
	if err := cmd.Process.Signal(os.Interrupt); err != nil && !errors.Is(err, os.ErrProcessDone) {
		_ = cmd.Process.Kill()
	}
	select {
	case <-exited:
	case <-time.After(devChildGrace):
		_ = cmd.Process.Kill()
		<-exited
	}
}
