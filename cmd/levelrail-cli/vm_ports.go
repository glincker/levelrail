package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
)

func (e *vmEnv) portEnv(owned ...int) localmode.PortEnv {
	// ref: 1b9515f5e7e3
	env := localmode.PortEnv{
		Min: lima.MinHostPort, Scan: vmPortProbes, Holder: e.holder, Owned: map[int]bool{},
		Probe: func(_ context.Context, port int) localmode.PortState {
			if e.portFree(port) {
				return localmode.PortFreeState
			}
			return localmode.PortInUse
		},
	}
	for _, p := range owned {
		env.Owned[p] = true
	}
	return env
}

// vmSpecs asks for the configured ports, or the first start preference when unset.
func vmSpecs(s vmruntime.Settings, prefs localmode.PortPrefs) []localmode.RoleSpec {
	from := prefs.From.Dashboard
	if from < lima.MinHostPort {
		from = localmode.DefaultDashboardPort
	}
	dash, ing := s.DashboardPort, s.IngressPort
	if dash == 0 {
		dash = prefs.Want.Dashboard
	}
	if ing == 0 {
		ing = vmIngressFrom
	}
	return []localmode.RoleSpec{
		{Role: localmode.RoleDashboard, Requested: dash, ScanFrom: from},
		{Role: localmode.RoleHTTP, Requested: ing, ScanFrom: vmIngressFrom},
	}
}

// choosePorts replaces unset or unusable ports in s with the recommendation and says what it found.
func (e *vmEnv) choosePorts(ctx context.Context, s *vmruntime.Settings, lookupEnv vmruntime.Lookup) ([]localmode.RoleReport, error) {
	prefs, err := localmode.PortPrefsFromEnv(lookupEnv)
	if err != nil {
		return nil, err
	}
	reports, err := localmode.PlanPorts(ctx, e.portEnv(), vmSpecs(*s, prefs))
	if err != nil {
		return reports, err
	}
	s.DashboardPort, s.IngressPort = reports[0].Recommended, reports[1].Recommended
	return reports, nil
}

// firstPorts picks the ports of a new VM: flags are binding, anything else is recommended and shown.
func (e *vmEnv) firstPorts(ctx context.Context, s *vmruntime.Settings, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	reports, err := e.choosePorts(ctx, s, lookupEnv)
	if err != nil {
		return err
	}
	for i, asked := range []int{f.dashPort, f.ingPort} {
		if asked > 0 && reports[i].Recommended != asked {
			return fmt.Errorf("%s: %s; choose another (recommended %d)", strings.ToLower(reports[i].Label), reports[i].Reason, reports[i].Recommended)
		}
	}
	_, _ = fmt.Fprintln(stdout, "Ports for the managed VM:")
	printPortTable(stdout, reports)
	for _, n := range ingressNotes(runtimeVM, reports) {
		_, _ = fmt.Fprintln(stdout, n)
	}
	if e.input != nil && f.dashPort == 0 && f.ingPort == 0 {
		if in := e.input(stdout); in != nil {
			chosen, err := askPorts(ctx, in, stdout, e.portEnv(), reports)
			if err != nil {
				return err
			}
			s.DashboardPort, s.IngressPort = chosen[localmode.RoleDashboard], chosen[localmode.RoleHTTP]
		}
	}
	_, _ = fmt.Fprintf(stdout, "Using dashboard %d and app HTTP %d.\n", s.DashboardPort, s.IngressPort)
	return nil
}

// restartPorts keeps stored ports usable before a start, replacing taken ones unless a change is being proven.
func (e *vmEnv) restartPorts(ctx context.Context, s *vmruntime.Settings, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	oldD, oldI := s.DashboardPort, s.IngressPort
	next := *s
	reports, err := e.choosePorts(ctx, &next, lookupEnv)
	if err != nil {
		return err
	}
	if next.DashboardPort == oldD && next.IngressPort == oldI {
		if s.PortChange == nil {
			return nil
		}
		s.PortChange = nil
		return e.updateSettings(func(cur *vmruntime.Settings) { cur.PortChange = nil })
	}
	if e.strictPorts {
		var why []string
		for _, r := range reports {
			if r.Recommended != r.Requested {
				why = append(why, r.Reason)
			}
		}
		return errors.New(strings.Join(why, "; "))
	}
	s.DashboardPort, s.IngressPort = next.DashboardPort, next.IngressPort
	_, _ = fmt.Fprintln(stdout, "A configured port cannot be used, so another one is taken:")
	printPortTable(stdout, reports)
	_, _ = fmt.Fprintf(stdout, "Using dashboard %d and app HTTP %d.\n", s.DashboardPort, s.IngressPort)
	warnStaleProfile(cliProg, oldD, s.DashboardPort, stdout, lookupEnv)
	s.PortChange = &vmruntime.PortChange{FromDashboard: oldD, ToDashboard: s.DashboardPort, FromIngress: oldI, ToIngress: s.IngressPort, At: time.Now().UTC().Format(time.RFC3339)}
	return e.updateSettings(func(cur *vmruntime.Settings) {
		cur.DashboardPort, cur.IngressPort, cur.PortChange = s.DashboardPort, s.IngressPort, s.PortChange
	})
}

func (h portHost) vmReport(ctx context.Context, f portFlags, prefs localmode.PortPrefs, lookupEnv func(string) (string, bool)) (portsReport, error) {
	rep := portsReport{Runtime: runtimeVM, MinPort: lima.MinHostPort}
	e, err := h.vm(lookupEnv)
	if err != nil {
		return rep, err
	}
	s, err := vmruntime.Load(e.settingsPath)
	switch {
	case errors.Is(err, vmruntime.ErrNotFound):
		if s, err = vmruntime.SeedFromEnv(lookupEnv); err != nil {
			return rep, err
		}
	case err != nil:
		return rep, err
	default:
		rep.Exists = true
	}
	current := map[string]int{}
	var owned []int
	if rep.Exists {
		current = map[string]int{localmode.RoleDashboard: s.DashboardPort, localmode.RoleHTTP: s.IngressPort}
		inst, ierr := e.instance(ctx)
		if ierr != nil {
			return rep, ierr
		}
		rep.Running = inst != nil && inst.Status == "Running"
		if rep.Running && s.Applied != nil {
			owned = []int{s.Applied.DashboardPort, s.Applied.IngressPort}
		}
	}
	if f.dashboard > 0 {
		s.DashboardPort = f.dashboard
	}
	if f.http > 0 {
		s.IngressPort = f.http
	}
	reports, perr := localmode.PlanPorts(ctx, e.portEnv(owned...), vmSpecs(s, prefs))
	rep.Roles = portRows(reports, current)
	rep.Notes = ingressNotes(runtimeVM, reports)
	return rep, perr
}

// checkSetPort refuses to store a changed port that another program holds.
func (e *vmEnv) checkSetPort(ctx context.Context, cur, next vmruntime.Settings) error {
	var owned []int
	if cur.Applied != nil && e.isRunning(ctx) {
		owned = []int{cur.Applied.DashboardPort, cur.Applied.IngressPort}
	}
	env := e.portEnv(owned...)
	if next.DashboardPort != cur.DashboardPort {
		return refuseUnusable(ctx, env, localmode.RoleDashboard, next.DashboardPort)
	}
	if next.IngressPort != cur.IngressPort {
		return refuseUnusable(ctx, env, localmode.RoleHTTP, next.IngressPort)
	}
	return nil
}
