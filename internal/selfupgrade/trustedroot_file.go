package selfupgrade

import (
	"fmt"
	"os"
	"path/filepath"
)

// EnvTrustedRoot names the file an operator supplies as the Sigstore trusted
// root. It must come from the operator, never from a bundle being verified.
const EnvTrustedRoot = "LEVELRAIL_SIGSTORE_TRUSTED_ROOT"

// OfflineHint tells an operator how to verify without reaching Sigstore.
const OfflineHint = "To verify offline, supply a trusted root with " + EnvTrustedRoot + "=FILE or --sigstore-trusted-root FILE (copy trusted_root.json from a connected machine over a trusted channel)"

// ErrTrustedRootUnsafe marks a cached root that a non-root user could have changed.
var ErrTrustedRootUnsafe = fmt.Errorf("trusted root file is not root-owned or is group or world writable")

// TrustedRootCandidates lists cached roots worth trying, most specific first.
func TrustedRootCandidates(home, tufCacheDir string) []string {
	// ref: e333de2b613e
	var c []string
	if home != "" {
		c = append(c, filepath.Join(home, ".sigstore", "root", "tuf-repo-cdn.sigstore.dev", "targets", "trusted_root.json"))
	}
	if tufCacheDir != "" {
		c = append(c,
			filepath.Join(tufCacheDir, "tuf-repo-cdn.sigstore.dev", "targets", "trusted_root.json"),
			filepath.Join(tufCacheDir, "targets", "trusted_root.json"))
	}
	return c
}

// ResolveTrustedRoot returns the operator supplied root when given. Otherwise
// it returns the first cached root that is root-owned and not group or world
// writable, or "" when none qualifies (verification then uses the TUF fetch).
func ResolveTrustedRoot(explicit, home, tufCacheDir string) string {
	if explicit != "" {
		return explicit
	}
	for _, p := range TrustedRootCandidates(home, tufCacheDir) {
		if trustedRootFileSafe(p) {
			return p
		}
	}
	return ""
}

func trustedRootFileSafe(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o022 != 0 {
		return false
	}
	return fileOwnedByRoot(fi)
}
