package nodepreflight

import (
	"regexp"
	"strings"
	"unicode"
)

// Host platform values. Reported by the node about itself, so they may change
// wording and defaults but must never grant trust.
const (
	PlatformSynology = "synology"

	ConfidenceConfirmed = "confirmed"
	// ConfidenceProbable means only the Docker root directory looks like a NAS.
	ConfidenceProbable = "probable"

	SourceVersionFile = "version_file"
	SourceDMI         = "dmi"
	SourceDockerRoot  = "docker_root"
)

const (
	dsmVersionFile = "/etc.defaults/VERSION"
	dmiVendorFile  = "/sys/class/dmi/id/sys_vendor"
	dmiSynology    = "Synology Inc."

	maxDriverLen  = 64
	maxRootDirLen = 256
)

var (
	nasDockerRoot  = regexp.MustCompile(`^/volume\d+/@docker(/|$)`)
	versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.\-]{0,31}$`)
)

// HostPlatform is the appliance OS under Docker. The zero value means an
// ordinary host.
type HostPlatform struct {
	Kind       string `json:"kind"`
	Version    string `json:"version,omitempty"`
	Confidence string `json:"confidence"`
	Source     string `json:"source"`
}

// DockerCapabilities is what the daemon's /info says it can do.
type DockerCapabilities struct {
	CPUQuota bool `json:"cpu_quota"`
	// NoCPUShares is inverted so a report from an older agent does not read as lacking shares.
	NoCPUShares   bool   `json:"no_cpu_shares,omitempty"`
	PidsLimit     bool   `json:"pids_limit"`
	CgroupVersion string `json:"cgroup_version,omitempty"`
	StorageDriver string `json:"storage_driver,omitempty"`
	RootDir       string `json:"root_dir,omitempty"`
}

// DetectHostPlatform tries the signals strongest first. readFile errors just
// mean the signal is absent, as in a container without the mount.
func DetectHostPlatform(readFile func(string) ([]byte, error), dockerRootDir string) HostPlatform {
	if b, err := readFile(dsmVersionFile); err == nil {
		if v, ok := parseDSMVersion(string(b)); ok {
			return HostPlatform{Kind: PlatformSynology, Version: v, Confidence: ConfidenceConfirmed, Source: SourceVersionFile}
		}
	}
	if b, err := readFile(dmiVendorFile); err == nil && strings.TrimSpace(string(b)) == dmiSynology {
		return HostPlatform{Kind: PlatformSynology, Confidence: ConfidenceConfirmed, Source: SourceDMI}
	}
	if nasDockerRoot.MatchString(dockerRootDir) {
		return HostPlatform{Kind: PlatformSynology, Confidence: ConfidenceProbable, Source: SourceDockerRoot}
	}
	return HostPlatform{}
}

func parseDSMVersion(content string) (string, bool) {
	kv := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			kv[k] = strings.Trim(v, `"`)
		}
	}
	v := kv["productversion"]
	if v == "" {
		return "", false
	}
	if b := kv["buildnumber"]; b != "" {
		v += "-" + b
	}
	if !versionPattern.MatchString(v) {
		return "", false
	}
	return v, true
}

// Sanitized drops anything a node could not have produced honestly.
func (p HostPlatform) Sanitized() HostPlatform {
	if p.Kind != PlatformSynology {
		return HostPlatform{}
	}
	if p.Confidence != ConfidenceConfirmed {
		p.Confidence = ConfidenceProbable
	}
	if p.Source != SourceVersionFile && p.Source != SourceDMI && p.Source != SourceDockerRoot {
		p.Source = ""
	}
	if !versionPattern.MatchString(p.Version) {
		p.Version = ""
	}
	return p
}

// Sanitized bounds the node-supplied strings.
func (c DockerCapabilities) Sanitized() DockerCapabilities {
	if c.CgroupVersion != "1" && c.CgroupVersion != "2" {
		c.CgroupVersion = ""
	}
	c.StorageDriver = printable(c.StorageDriver, maxDriverLen)
	c.RootDir = printable(c.RootDir, maxRootDirLen)
	return c
}

func printable(s string, limit int) string {
	if len(s) > limit || strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return ""
	}
	return s
}
