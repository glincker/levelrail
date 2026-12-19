package selfupgrade

import (
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/version"
)

// ExitDowngradeRefused is the process exit status when a binary refuses to
// start on a database written by a newer release. systemd can be told not to
// restart on it (RestartPreventExitStatus).
const ExitDowngradeRefused = 78

// GuardInput describes a binary that found a database newer than itself.
type GuardInput struct {
	BinaryVersion string
	BinarySchema  int
	DBSchema      int
	// DBVersion is the release that last ran on the database, "" if unknown.
	DBVersion string
	// Program is the executable's name, used in the recovery commands.
	Program string
	// InstallerCommand is the verified installer invocation prefix, for
	// example "curl -fsSL <url> | sudo".
	InstallerCommand string
}

// DowngradeMessage explains the refusal and gives the exact recovery
// commands. Migrations only go forward, so the database cannot be opened by
// an older binary, and the message says which release to run instead.
func DowngradeMessage(in GuardInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "refusing to start: this binary (%s, schema %d) is older than the database (schema %d", in.BinaryVersion, in.BinarySchema, in.DBSchema)
	if in.DBVersion != "" {
		fmt.Fprintf(&b, ", last run by %s", in.DBVersion)
	}
	b.WriteString("). Migrations are forward-only, so nothing was changed and the data is intact.\n")
	target := in.DBVersion
	if target == "" {
		target = "the newest release"
	}
	fmt.Fprintf(&b, "Fix: run %s or newer.\n", target)
	if in.DBVersion != "" {
		fmt.Fprintf(&b, "  1. Install it: %s LEVELRAIL_VERSION=%s sh -s upgrade\n", in.InstallerCommand, in.DBVersion)
	} else {
		fmt.Fprintf(&b, "  1. Install it: %s sh -s upgrade\n", in.InstallerCommand)
	}
	fmt.Fprintf(&b, "  2. Or, if you must run %s, restore the backup taken before the upgrade: sudo %s restore-snapshot --list, then sudo %s restore-snapshot <name>.\n",
		in.BinaryVersion, in.Program, in.Program)
	b.WriteString("     Anything changed since the upgrade is lost if you restore that backup.\n")
	return b.String()
}

// ExitPathRefused is the exit status when the database was last run by a
// release from which this binary is not a supported jump. Nothing is migrated.
const ExitPathRefused = 79

// PathInput describes a jump the supported-path rule does not allow.
type PathInput struct {
	From, To string
	Path     version.UpgradePath
	Program  string
	// InstallerCommand is the verified installer invocation prefix.
	InstallerCommand string
	// SelfUpgrade adds the self-upgrade hop command and the typed override.
	SelfUpgrade bool
}

// PathBlocked reports whether a resolved path must stop the upgrade.
func PathBlocked(p version.UpgradePath) bool {
	return p.Status == version.PathNeedsStop || p.Status == version.PathUnsupported
}

// CheckPath resolves from to to against the rule compiled into this binary.
func CheckPath(from, to string) (version.UpgradePath, error) {
	rule, err := version.EmbeddedUpgradePathRule()
	if err != nil {
		return version.UpgradePath{}, err
	}
	return version.ResolveUpgradePath(rule, from, to)
}

// PathMessage names the stop to install first (or says the source is too old)
// with the exact command, and points at the offline option.
func PathMessage(in PathInput) string {
	var b strings.Builder
	if in.Path.Status == version.PathUnsupported {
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
	if in.SelfUpgrade {
		b.WriteString("To go anyway, accepting the risk, add --allow-unsupported-path and type the confirmation.\n")
	}
	return b.String()
}
