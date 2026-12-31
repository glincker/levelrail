package selfupgrade

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/glincker/levelrail/kit/semver"
	"github.com/glincker/levelrail/kit/upgrade"
)

// signedFrom is the first release that publishes a signature bundle.
const signedFrom = "0.2.0"

// Refusals that change nothing on the host.
var (
	ErrChecksumMismatch  = errors.New("downloaded binary does not match its published checksum")
	ErrChecksumMissing   = errors.New("release publishes no checksum for this binary")
	ErrSignatureInvalid  = errors.New("release signature verification failed")
	ErrSignatureRequired = errors.New("signature verification is required but unavailable")
	ErrSignaturePinned   = errors.New("this host only accepts signed releases")
	ErrBreakingNotAcked  = errors.New("breaking changes need acknowledgement")
	ErrDowngrade         = errors.New(upgrade.DowngradeRefusal)
	ErrVersionMismatch   = errors.New("downloaded binary reports a different version than requested")
	ErrMigrationCheck    = errors.New("migration dry-run failed")
	ErrNotHealthy        = errors.New("new release did not become healthy")
	// ErrDryRunUnsupported is returned by a migration check when the target
	// binary has no dry-run subcommand, which is not a failure.
	ErrDryRunUnsupported = errors.New("target binary has no migration dry-run")
)

// ParseChecksums reads sha256sum output into name to hex digest.
func ParseChecksums(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 || len(fields[0]) != sha256.Size*2 {
			continue
		}
		out[strings.TrimPrefix(fields[1], "*")] = strings.ToLower(fields[0])
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read checksums: %w", err)
	}
	return out, nil
}

// VerifyChecksum checks the file at path against asset's entry in the
// checksums file.
func VerifyChecksum(path, checksumsPath, asset string) error {
	cf, err := os.Open(checksumsPath) //nolint:gosec // path is under the upgrade's own work directory
	if err != nil {
		return fmt.Errorf("open checksums: %w", err)
	}
	defer func() { _ = cf.Close() }()
	sums, err := ParseChecksums(cf)
	if err != nil {
		return err
	}
	want, ok := sums[asset]
	if !ok {
		return fmt.Errorf("%w: %s is not listed in checksums.txt", ErrChecksumMissing, asset)
	}
	f, err := os.Open(path) //nolint:gosec // path is under the upgrade's own work directory
	if err != nil {
		return fmt.Errorf("open binary: %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash binary: %w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%w: expected %s, got %s", ErrChecksumMismatch, want, got)
	}
	return nil
}

// Signature modes, the same vocabulary as the installer's APP_INSTALL_VERIFY.
const (
	VerifyAuto    = "auto"
	VerifyRequire = "require"
	VerifyOff     = "off"
)

// Signer verifies a cosign keyless bundle over a checksums file.
type Signer struct {
	Mode           string
	CosignPath     string
	IdentityRegexp string
	Issuer         string
	// Pinned is set once this host has verified a release signature: from
	// then on a missing bundle or cosign is refused unless Mode is off.
	Pinned bool
	// Version is the release being verified. A missing bundle is tolerated
	// only when it is known to be older than the first signed release.
	Version string
	// OnVerified runs after a successful verification, to write the pin.
	OnVerified func()
	// TUFCacheDir keeps Sigstore trust metadata between runs; empty uses the default.
	TUFCacheDir string
	// TrustedRootPath is an operator supplied trusted_root.json. When set no
	// TUF fetch happens, so verification works offline.
	TrustedRootPath string
	// Run executes an external cosign; when it and CosignPath are both unset
	// the signature is verified in process.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// PinEscapeHint names the documented, explicit ways past a pinned refusal.
const PinEscapeHint = "Retry when this host can reach Sigstore, override once with --verify off (APP_INSTALL_VERIFY=off), or clear the pin with self-upgrade --unpin-signature"

// DetailOffWhilePinned is the timeline detail for an operator override.
const DetailOffWhilePinned = "signature check disabled by the operator although this host is pinned to signed releases"

func (s Signer) unavailable(reason string) (string, error) {
	if s.Pinned {
		return "", fmt.Errorf("%w: %s, and this host has verified a signed release before. %s", ErrSignaturePinned, reason, PinEscapeHint)
	}
	if s.Mode == VerifyRequire {
		return "", fmt.Errorf("%w: %s", ErrSignatureRequired, reason)
	}
	return reason + ", checksum only", nil
}

// preSigning reports whether v is a release cut before signing. Unknown is not.
func preSigning(v string) bool {
	cmp, ok := semver.Compare(v, signedFrom)
	return ok && cmp < 0
}

// Verify returns a human detail for the timeline. A failed verification is
// always an error, and so is a missing bundle unless Version predates signing
// or Mode is off. A missing cosign is an error in require mode or once pinned.
func (s Signer) Verify(ctx context.Context, checksumsPath, bundlePath string) (string, error) {
	if s.Mode == VerifyOff {
		if s.Pinned {
			return DetailOffWhilePinned, nil
		}
		return "signature check disabled", nil
	}
	if bundlePath == "" {
		detail, err := s.unavailable("release publishes no signature bundle")
		if err != nil || preSigning(s.Version) {
			return detail, err
		}
		return "", fmt.Errorf("%w: release publishes no signature bundle, every release from %s is signed. Override once with --verify off (APP_INSTALL_VERIFY=off)", ErrSignatureRequired, signedFrom)
	}
	if s.Run == nil && s.CosignPath == "" {
		return s.verifyInProcess(checksumsPath, bundlePath)
	}
	bin := s.CosignPath
	if bin == "" {
		bin = "cosign"
	}
	run := s.Run
	if run == nil {
		if _, err := exec.LookPath(bin); err != nil {
			return s.unavailable("cosign is not installed")
		}
		run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput() //nolint:gosec // fixed verifier binary, argv only
		}
	}
	args := []string{"verify-blob", "--bundle", bundlePath}
	if s.TrustedRootPath != "" {
		args = append(args, "--trusted-root", s.TrustedRootPath)
	}
	args = append(args, "--certificate-identity-regexp", s.IdentityRegexp,
		"--certificate-oidc-issuer", s.Issuer, checksumsPath)
	out, err := run(ctx, bin, args...)
	if err != nil {
		hint := ""
		if s.TrustedRootPath == "" {
			hint = ". " + OfflineHint
		}
		return "", fmt.Errorf("%w: %s%s", ErrSignatureInvalid, strings.TrimSpace(string(out)), hint)
	}
	if s.OnVerified != nil {
		s.OnVerified()
	}
	return "cosign keyless signature verified", nil
}

func (s Signer) verifyInProcess(checksumsPath, bundlePath string) (string, error) {
	err := verifyBundle(checksumsPath, bundlePath, s.IdentityRegexp, s.Issuer, s.TUFCacheDir, s.TrustedRootPath)
	switch {
	case errors.Is(err, errTrustRoot):
		detail, uerr := s.unavailable("the Sigstore trust root could not be loaded. " + OfflineHint)
		return detail, Temporary(uerr)
	case err != nil:
		return "", fmt.Errorf("%w: %w", ErrSignatureInvalid, err)
	}
	if s.OnVerified != nil {
		s.OnVerified()
	}
	return "sigstore keyless signature verified", nil
}
