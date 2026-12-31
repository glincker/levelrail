// Package upgradespace checks the guest has room for the copy an upgrade makes, before anything stops.
package upgradespace

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// EnvReserveMiB is the free space that must remain after the copy.
const (
	EnvReserveMiB     = "APP_VM_UPGRADE_RESERVE_MIB"
	defaultReserveMiB = 1024
	mib               = 1 << 20
	gib               = 1 << 30
)

// sizeScript totals the paths that exist. Files that vanish while du walks a live folder are fine,
// any other du error fails.
const sizeScript = `n=$#; for p; do if [ -e "$p" ]; then set -- "$@" "$p"; fi; done; shift "$n"
[ $# -gt 0 ] || { echo 0; exit 0; }
t=$(mktemp) || exit 1
out=$(LC_ALL=C du -sbc -- "$@" 2>"$t"); rc=$?
if [ "$rc" -ne 0 ] && grep -qv 'No such file or directory' "$t"; then cat "$t" >&2; rm -f "$t"; exit "$rc"; fi
rm -f "$t"; printf '%s\n' "$out"`

// Runner runs argv as root in the guest and returns stdout.
type Runner func(ctx context.Context, argv ...string) ([]byte, error)

// Check compares the size of the data folder and binary with free space. An unreadable answer
// is an error, so the upgrade stops before touching a working server.
func Check(ctx context.Context, run Runner, dataDir, binary string, lookup func(string) (string, bool)) error {
	// ref: 26c92a1f9fee
	reserve := int64(defaultReserveMiB)
	if v, ok := lookup(EnvReserveMiB); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil || n < 0 {
			return fmt.Errorf("%s: %q is not a number of MiB", EnvReserveMiB, v)
		}
		reserve = n
	}
	used, err := number(ctx, run, "sh", "-c", sizeScript, "sh", dataDir, binary)
	if err != nil {
		return fmt.Errorf("measure the server's data: %w", err)
	}
	free, err := number(ctx, run, "df", "-B1", "--output=avail", "--", path.Dir(dataDir))
	if err != nil {
		return fmt.Errorf("measure free space: %w", err)
	}
	if need := used + reserve*mib; free < need {
		return fmt.Errorf("the upgrade needs %.1f GiB free in the VM for its backup and there is %.1f GiB; "+
			"nothing was changed. Free space with `vm clean --yes`, or grow the disk with `vm set disk <GiB>`",
			float64(need)/gib, float64(free)/gib)
	}
	return nil
}

// number reads the first field of the last line, which holds the total of du and the value of df.
func number(ctx context.Context, run Runner, argv ...string) (int64, error) {
	out, err := run(ctx, argv...)
	if err != nil {
		return 0, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	f := strings.Fields(lines[len(lines)-1])
	if len(f) == 0 {
		return 0, fmt.Errorf("%s printed nothing", argv[0])
	}
	return strconv.ParseInt(f[0], 10, 64)
}
