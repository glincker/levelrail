package attention

// Kinds for problems of attached appliances and server hardware.
const (
	// KindProxmoxBackup is a Proxmox guest whose backup failed or is stale.
	KindProxmoxBackup = "proxmox_backup"
	// KindNASProblem is a connected TrueNAS or Unraid server reporting a problem.
	KindNASProblem = "nas_problem"
	// KindBMCFault is a critical sensor or system health on a management controller.
	KindBMCFault = "bmc_fault"
	// KindHostIO is a disk or network interface warning that lasted over the average window.
	KindHostIO = "host_io"
)

// ApplianceItem builds one item of the kinds above; id keeps items of one subject apart.
func ApplianceItem(severity, kind, id, subject, detail, link string, params map[string]string) Item {
	// ref: 173fccb71f29
	it := newItem(severity, kind, subject, detail)
	it.ID = kind + ":" + id
	if link != "" {
		it.Link = link
	}
	it.Params = params
	return it
}
