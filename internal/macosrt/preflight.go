package macosrt

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
)

// PreflightLimits are the minimums below which VM setup is refused.
type PreflightLimits struct {
	MinFreeGiB   int
	MinMemoryGiB int
}

// RemoteHint is the way out when this Mac cannot run the VM.
func RemoteHint() string {
	// ref: d850cf46b57d
	return "You can use a remote server instead: install the server on a Linux machine, then run `" +
		brand.DefaultClientCommand() + " login https://<your-server>`."
}

// appleChip also holds for an amd64 build running under Rosetta.
func appleChip(d Deps) bool {
	if d.GOARCH == "arm64" {
		return true
	}
	if d.Sysctl == nil {
		return false
	}
	v, err := d.Sysctl("hw.optional.arm64")
	return err == nil && strings.TrimSpace(v) == "1"
}

// Preflight returns why this Mac cannot set up the VM, or nil. An unreadable probe never blocks.
func Preflight(d Deps, l PreflightLimits) error {
	for _, r := range []Result{archCheck(d), versionCheck(d), vzCheck(d)} {
		if r.Status == StatusFail {
			return blocked(r.Message)
		}
	}
	if free, err := d.FreeBytes(d.DataDir); err == nil && free < int64(l.MinFreeGiB)*bytesPerGiB {
		return blocked(fmt.Sprintf("%d GiB of disk is free and the VM needs at least %d GiB", free/bytesPerGiB, l.MinFreeGiB))
	}
	raw, err := d.Sysctl("hw.memsize")
	if err != nil {
		return nil //nolint:nilerr // see above
	}
	mem, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err == nil && mem < int64(l.MinMemoryGiB)*bytesPerGiB {
		return blocked(fmt.Sprintf("this Mac has %d GiB of memory and the VM needs at least %d GiB", mem/bytesPerGiB, l.MinMemoryGiB))
	}
	return nil
}

func blocked(reason string) error {
	return errors.New("this Mac cannot run the VM: " + reason + ".\n" + RemoteHint())
}

// limaCauses is ordered: a certificate or proxy error also reads as a failed download.
var limaCauses = []struct {
	reason   string
	patterns []string
}{
	{"macOS refused to start a virtual machine (virtualization is blocked or unavailable)",
		[]string{"virtualization is not available", "does not support virtualization", "com.apple.security.virtualization", "hv_vm_create", "hv_unsupported"}},
	{"a proxy or TLS certificate problem blocked a download; on a work network set the proxy and company CA with `vm set proxy` and `vm set ca-file`",
		[]string{"x509:", "certificate signed by unknown authority", "tls: ", "tls handshake", "proxyconnect", "proxy authentication required"}},
	{"a download was blocked or the network is unreachable",
		[]string{"failed to download", "failed to fetch", "no such host", "network is unreachable"}},
}

// ExplainLima adds the plain reason and the remote option to a recognised limactl failure.
func ExplainLima(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	for _, c := range limaCauses {
		for _, p := range c.patterns {
			if strings.Contains(msg, p) {
				return fmt.Errorf("%w\nLikely cause: %s.\n%s", err, c.reason, RemoteHint())
			}
		}
	}
	return err
}
