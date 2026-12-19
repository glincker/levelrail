package version

import (
	"fmt"
	"strings"
)

// PathInput describes a jump the supported-path rule does not allow.
type PathInput struct {
	From, To string
	Path     UpgradePath
	Program  string
	// InstallerCommand is the verified installer invocation prefix.
	InstallerCommand string
	// SelfUpgrade adds the self-upgrade hop command.
	SelfUpgrade bool
}

// PathBlocked reports whether a resolved path must stop the upgrade.
func PathBlocked(p UpgradePath) bool {
	return p.Status == PathNeedsStop || p.Status == PathUnsupported
}

// CheckPath resolves from to to against the rule compiled into this binary.
func CheckPath(from, to string) (UpgradePath, error) {
	rule, err := EmbeddedUpgradePathRule()
	if err != nil {
		return UpgradePath{}, err
	}
	return ResolveUpgradePath(rule, from, to)
}

// PathMessage names the stop to install first (or says the source is too old)
// with the exact command, and points at the offline option.
func PathMessage(in PathInput) string {
	var b strings.Builder
	if in.Path.Status == PathUnsupported {
		fmt.Fprintf(&b, "refusing: %s is too old to go straight to %s (the oldest supported source is %s). Nothing was changed and the data is intact.\n", in.From, in.To, in.Path.MinFrom)
		fmt.Fprintf(&b, "Fix: upgrade %s to a supported stop first: %s\n", in.From, strings.Join(in.Path.Stops, ", "))
	} else {
		fmt.Fprintf(&b, "refusing: going from %s straight to %s skips a release that must run once. Nothing was changed and the data is intact.\n", in.From, in.To)
		fmt.Fprintf(&b, "Fix: install %s first, let it start once, then continue to %s.\n", in.Path.NextStop, in.To)
		fmt.Fprintf(&b, "  Run: %s LEVELRAIL_VERSION=%s sh -s upgrade\n", in.InstallerCommand, in.Path.NextStop)
		if in.SelfUpgrade {
			fmt.Fprintf(&b, "  Or:  sudo %s self-upgrade --to %s\n", in.Program, in.Path.NextStop)
		}
	}
	b.WriteString("Offline host: carry that release's offline bundle over and apply it (docs/offline-install.md).\n")
	return b.String()
}
