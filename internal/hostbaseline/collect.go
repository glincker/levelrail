package hostbaseline

import "github.com/glincker/levelrail/internal/store"

// Section names, used as store.NodeSnapshot keys.
const (
	SectionSSHD     = "sshd"
	SectionDocker   = "docker"
	SectionAccounts = "accounts"
	SectionSSHKeys  = "ssh_keys"
	SectionFirewall = "firewall"
	SectionCron     = "cron"
)

// Collect snapshots the server whose filesystem root is root ("/" on a live host).
func Collect(root string) store.NodeSnapshot {
	// ref: 4a91d87b6dcf
	return store.NodeSnapshot{
		SectionSSHD:     collectSSHD(root),
		SectionDocker:   collectDockerDaemon(root),
		SectionAccounts: collectAccounts(root),
		SectionSSHKeys:  collectSSHKeys(root),
		SectionFirewall: collectFirewall(root),
		SectionCron:     collectCron(root),
	}
}
