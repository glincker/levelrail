package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// vmHiddenChecks are checks of this host, its firewall and public reachability. They mean nothing,
// or give wrong advice, for the managed VM on a Mac. A check that covers joined nodes is never here.
var vmHiddenChecks = map[string]bool{
	"firewall": true, "host_swap": true, "port_http": true, "port_https": true, "network": true,
	"ingress_reach": true, "ingress_edge": true, "ingress_survives": true, "dashboard_https": true,
	"dns_domains": true, "host_readiness": true, "host_overcommit": true, "unit_protection": true, "cloud_provider": true,
	"cloud_firewall_layers": true, "idle_reclaim_risk": true, "published_port_reachability": true,
}

// localExposure prefixes the rows about containers of the VM itself.
const localExposure = "exposure_local_"

// vmDashboardPort is the dashboard port of this Mac's VM, or 0 when there is none.
var vmDashboardPort = func() int {
	e, err := newVMEnv(os.LookupEnv)
	if err != nil {
		return 0
	}
	s, err := vmruntime.Load(e.settingsPath)
	if err != nil {
		return 0
	}
	return s.DashboardPort
}

// doctorOnManagedVM reports the profile vm login saves, pointing at this computer.
func doctorOnManagedVM(in doctorClientInput) bool {
	// ref: a515d0dd8245
	if in.Profile != apiclient.LocalProfile || in.Creds.LocalDevDataDir != "" {
		return false
	}
	u, err := url.Parse(in.APIURL)
	if err != nil || u.Port() != strconv.Itoa(vmDashboardPort()) {
		return false
	}
	h := u.Hostname()
	return h == vmruntime.DashboardHost || h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// doctorVMStopped is true when nothing listens on the forwarded port.
func doctorVMStopped(ctx context.Context, in doctorClientInput, lookupEnv func(string) (string, bool)) bool {
	u, err := url.Parse(in.APIURL)
	if err != nil || u.Port() == "" {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, durationEnv(lookupEnv, envDoctorAPITimeout, defaultDoctorAPIWait))
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(cctx, "tcp", net.JoinHostPort("127.0.0.1", u.Port()))
	if err != nil {
		return true
	}
	_ = conn.Close()
	return false
}

// markServerOnlyChecks flags findings that do not apply to the managed VM and keeps them in the report.
func markServerOnlyChecks(r systemDoctorResource) (systemDoctorResource, int) {
	// The exposure summary counts every node, so it is hidden only when nothing else is exposed.
	localOnly, anyLocal := true, false
	for _, c := range r.Checks {
		if c.CheckID == "exposure" && c.Code != "exposure" && c.Status != "ok" {
			local := strings.HasPrefix(c.Code, localExposure)
			anyLocal, localOnly = anyLocal || local, localOnly && local
		}
	}
	checks := append([]doctorCheckResource{}, r.Checks...)
	hidden, failed := 0, false
	for i, c := range checks {
		// The sign in from vm login is short lived on purpose.
		shortToken := c.Code == "tokens_hygiene" && strings.Contains(c.Message, "expire soon") && !strings.Contains(c.Message, "emergency") && !strings.Contains(c.Message, "expired")
		local := strings.HasPrefix(c.Code, localExposure) || (c.Code == "exposure" && anyLocal && localOnly)
		if c.Status != "ok" && (vmHiddenChecks[c.CheckID] || vmHiddenChecks[c.Code] || shortToken || local) {
			checks[i].NotApplicable = true
			hidden++
			continue
		}
		failed = failed || c.Status == "fail"
	}
	r.Checks, r.OK = checks, !failed
	return r, hidden
}

// applicableChecks drops the flagged rows, for text output, counts and fixes.
func applicableChecks(r systemDoctorResource) systemDoctorResource {
	kept := []doctorCheckResource{}
	for _, c := range r.Checks {
		if !c.NotApplicable {
			kept = append(kept, c)
		}
	}
	r.Checks = kept
	return r
}

func vmStoppedError(prog string) error {
	return fmt.Errorf("the VM is not running; run `%s vm start`, then `%[1]s doctor`", prog)
}
