package api

import (
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/localmode"
)

// Commands a person on the Mac can run; the server's own shell is inside the VM.
const (
	macVMUpgradeCommand   = "levelrail-cli vm upgrade"
	localDevUpdateCommand = "levelrail-cli update"
	macVMRestartHint      = "restart This Mac in the app, or run `levelrail-cli vm restart`"
)

// Kinds of local install, as the preflight reports them.
const (
	installKindMacVM    = "mac_vm"
	installKindLocalDev = "local_dev"
)

func localInstallKind() string {
	// ref: ba10fb3da8ee
	if vm, _ := managedVM(); vm {
		return installKindMacVM
	}
	if localmode.Enabled(os.Getenv) {
		return installKindLocalDev
	}
	return ""
}

// macVMHiddenChecks are findings about reaching this host from a network, which the managed VM
// never is. Swap, disk, certificate, backup, sign in and port conflicts stay: they hold on a Mac.
var macVMHiddenChecks = map[string]bool{
	"firewall": true, "dashboard_https": true, "public_ip": true,
	"cloud_firewall_layers": true, "idle_reclaim_risk": true, "published_port_reachability": true,
}

const (
	macVMExternalReachPrefix = "external_reachability_"
	macVMLocalExposurePrefix = doctorExposureCode + "_" + localNodeLabel + "_"
)

// localExposureOnly reports that every exposed port listed belongs to the VM itself.
func localExposureOnly(checks []doctorCheckResource) bool {
	found := false
	for _, c := range checks {
		if c.CheckID != doctorExposureCode || c.Code == doctorExposureCode || c.Status == doctorStatusOK {
			continue
		}
		if !isLocalExposure(c.Code) {
			return false
		}
		found = true
	}
	return found
}

// isLocalExposure skips the unreachable row: an unaudited node is still worth saying.
func isLocalExposure(code string) bool {
	return strings.HasPrefix(code, macVMLocalExposurePrefix) && !strings.HasSuffix(code, "_unreachable")
}

// macVMHint rewrites a fix written for a Linux server, without dropping the finding.
func macVMHint(c doctorCheckResource) doctorCheckResource {
	switch {
	case c.Status == doctorStatusOK:
	case c.Code == "docker":
		c.Fix = macVMRestartHint
	case strings.Contains(c.Fix, "install.sh") || strings.Contains(c.Fix, "installer"):
		c.Fix = ""
	case strings.Contains(c.Fix, "sudo ") || strings.Contains(c.Fix, "systemctl "):
		c.Fix = "Run this inside the VM (`levelrail-cli vm shell`): " + c.Fix
	}
	return c
}

// splitMacVMChecks sets aside what cannot apply to the managed VM; elsewhere it changes nothing.
func splitMacVMChecks(checks []doctorCheckResource) (kept, hidden []doctorCheckResource) {
	if vm, _ := managedVM(); !vm {
		return checks, nil
	}
	localOnly := localExposureOnly(checks)
	kept = make([]doctorCheckResource, 0, len(checks))
	for _, c := range checks {
		server := macVMHiddenChecks[c.CheckID] || macVMHiddenChecks[c.Code] ||
			strings.HasPrefix(c.Code, macVMExternalReachPrefix) || isLocalExposure(c.Code) ||
			(c.Code == doctorExposureCode && localOnly)
		if server && c.Status != doctorStatusOK {
			hidden = append(hidden, c)
			continue
		}
		kept = append(kept, macVMHint(c))
	}
	return kept, hidden
}
