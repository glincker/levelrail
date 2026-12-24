package api

import (
	"os"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
)

// Install kinds: how the control plane process is run.
const (
	InstallContainer = "container"
	InstallService   = "service"
	InstallBinary    = "binary"
)

// InstallInfo is how this control plane runs and whether it can replace itself.
type InstallInfo struct {
	Kind string `json:"kind"`
	// Manager is "compose" or "unraid" when the container's labels say so.
	Manager string `json:"manager,omitempty"`
	// Host is "synology" when the mount sources show one.
	Host string `json:"host,omitempty"`
	// PinnedImage is set when the image reference names one release.
	PinnedImage string `json:"pinned_image,omitempty"`
	// Blocker is a stable code, empty when the server can upgrade itself.
	Blocker string `json:"blocker,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// FixCommand removes the blocker; ManualCommand upgrades without it.
	FixCommand    string `json:"fix_command,omitempty"`
	ManualCommand string `json:"manual_command,omitempty"`
}

// hostBlockerCodes maps the reasons hostCanLaunch gives to their codes.
var hostBlockerCodes = map[string]string{
	reasonNotRoot:      "not_root",
	reasonNoSystemd:    "no_systemd",
	reasonNoSystemdRun: "no_systemd_run",
}

func (c *selfUpgradeConfig) install() InstallInfo {
	// ref: af58c3816cf9
	if c.container != nil {
		return c.container.Install()
	}
	info := InstallInfo{Kind: InstallBinary}
	// systemd sets INVOCATION_ID for every unit it starts.
	if os.Getenv("INVOCATION_ID") != "" {
		info.Kind = InstallService
	}
	if ok, why := c.canLaunch(); !ok {
		info.Blocker, info.Reason = "unsupported", why
		if code := hostBlockerCodes[why]; code != "" {
			info.Blocker = code
		}
	}
	return info
}

func (rt *Router) newestBackupAt() string {
	if rt.dataDir == "" {
		return ""
	}
	at, ok, err := cpbackup.NewManager(nil, rt.dataDir).Newest()
	if err != nil || !ok {
		return ""
	}
	return at.Format(time.RFC3339)
}
