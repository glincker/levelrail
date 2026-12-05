package guest

import (
	"slices"
	"strings"
)

// Guest files the host reads to follow provisioning and the guest control plane reads to know where it runs.
const (
	ProvisionStatePath = "/var/lib/levelrail/provision-state"
	ManagedMarkerPath  = "/etc/levelrail/managed-vm"
	ProvisionLogPath   = "/var/log/cloud-init-output.log"
	dpkgLogPath        = "/var/log/dpkg.log"
	aptTermLogPath     = "/var/log/apt/term.log"
	failedPrefix       = "failed:"
	markerHostKey      = "host="
)

// HostLabels are the only host model names that may enter the guest. Longer names come first.
var HostLabels = []string{"MacBook Pro", "MacBook Air", "MacBook Neo", "MacBook", "Mac mini", "Mac Studio", "Mac Pro", "iMac"}

// ParseHostLabel picks the model family out of a product name such as "MacBook Pro (14-inch, 2024)".
// Anything else yields an empty string.
func ParseHostLabel(product string) string {
	// ref: 8138d897bbc4
	product = strings.TrimSpace(product)
	for _, l := range HostLabels {
		if product == l || strings.HasPrefix(product, l+" ") {
			return l
		}
	}
	return ""
}

// ParseManagedMarker returns the host label of a marker file; unknown values read as empty.
func ParseManagedMarker(raw []byte) string {
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), markerHostKey); ok && slices.Contains(HostLabels, v) {
			return v
		}
	}
	return ""
}

// The state file holds "<stage> <boot id>"; the trap turns an aborted script into a failed stage.
const stageHelpers = `LR_STAGE=files
lr_write() { install -d -m 0755 /var/lib/levelrail; printf '%s %s\n' "$1" "$(cat /proc/sys/kernel/random/boot_id)" > ` + ProvisionStatePath + `; }
lr_stage() { LR_STAGE="$1"; lr_write "$1"; }
trap 'rc=$?; if [ "$rc" -ne 0 ]; then lr_write "` + failedPrefix + `$LR_STAGE" || true; fi' EXIT
lr_stage files
`

func markerScript(o Options) string {
	return "install -d -m 0755 /etc/levelrail\nprintf 'runtime=lima\\n" + markerHostKey + "%s\\n' '" + o.HostLabel + "' > " + ManagedMarkerPath + "\nchmod 0644 " + ManagedMarkerPath + "\n"
}

// ProgressCommand prints the stage and the sizes of the provisioning logs, so a change means progress.
func ProgressCommand() []string {
	return []string{"sudo", "sh", "-c", "cat " + ProvisionStatePath + " 2>/dev/null; stat -c %s " + ProvisionLogPath + " " + dpkgLogPath + " " + aptTermLogPath + " 2>/dev/null; true"}
}

// ParseStage reads the state file, ignoring one left by another boot.
func ParseStage(raw []byte, bootID string) (stage string, failed bool) {
	line, _, _ := strings.Cut(string(raw), "\n")
	name, boot, ok := strings.Cut(strings.TrimSpace(line), " ")
	if !ok || bootID == "" || boot != strings.TrimSpace(bootID) {
		return "", false
	}
	return name, strings.HasPrefix(name, failedPrefix)
}
