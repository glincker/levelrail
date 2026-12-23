// Package registrypin is the one place image digests are recorded: the
// helper images the control plane starts and the agent image digest of this
// release. It is a leaf so provisioning and reconcile code can share it.
package registrypin

import (
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
)

var digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ValidDigest reports whether d is a full sha256 content digest.
func ValidDigest(d string) bool { return digestRe.MatchString(d) }

// Ref joins a tagged reference with its digest. An empty or malformed digest
// leaves the tag alone, so an unverified entry never yields a broken ref.
func Ref(tagged, digest string) string {
	// ref: 278e7c8d89d6
	if !ValidDigest(digest) || strings.Contains(tagged, "@") {
		return tagged
	}
	return tagged + "@" + digest
}

// Helper images, pinned by multi-arch index digest (tag kept for reading).
// An entry with an empty digest keeps the tag and is flagged by UnpinnedHelpers.
var helperTable = []struct{ tagged, digest string }{
	{"alpine:3.20", "sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc"},
	{"registry:2", "sha256:a3d8aaa63ed8681a604f1dea0aa03f100d5895b6a58ace528858a7b332415373"},
	{"nicolaka/netshoot:v0.16", "sha256:b09d9b21381f47a79b3cbcb30da25266dc17186ea00ae65e99fdc51396f48e70"},
}

// Helper images by role, resolved from helperTable.
var (
	Alpine   = helperRef("alpine:3.20")
	Registry = helperRef("registry:2")
	Netshoot = helperRef("nicolaka/netshoot:v0.16")
)

func helperRef(tagged string) string {
	for _, h := range helperTable {
		if h.tagged == tagged {
			return Ref(h.tagged, h.digest)
		}
	}
	return tagged
}

// UnpinnedHelpers lists helper images that still pull by tag only.
func UnpinnedHelpers() []string {
	var out []string
	for _, h := range helperTable {
		if !ValidDigest(h.digest) {
			out = append(out, h.tagged)
		}
	}
	return out
}

// agentImageDigest is set at release build time with -ldflags -X when the
// release pipeline knows the published agent digest.
var agentImageDigest string

// AgentDigestEnv lets an installer or operator supply the release's agent
// image digest when the binary was built without one.
const AgentDigestEnv = "LEVELRAIL_AGENT_IMAGE_DIGEST"

// AgentDigest is the agent image digest for this release, or "" when none is
// known. The environment wins so a packaged build can be corrected in place.
func AgentDigest() string {
	if d := strings.TrimSpace(os.Getenv(AgentDigestEnv)); ValidDigest(d) {
		return d
	}
	if ValidDigest(agentImageDigest) {
		return agentImageDigest
	}
	return ""
}

var warnOnce sync.Once

// PinAgent adds the release digest to a default agent image ref
// (ghcr.io/glincker/<agent>:<tag>, mirror prefix allowed). Other refs, refs
// already pinned, or no known digest return ref unchanged.
func PinAgent(ref, agentName string) string {
	if agentName == "" || strings.Contains(ref, "@") || !strings.Contains(ref, "ghcr.io/glincker/"+agentName+":") {
		return ref
	}
	d := AgentDigest()
	if d == "" {
		warnOnce.Do(func() {
			slog.Warn("agent image digest unknown, pulling the agent image by tag", "image", ref, "env", AgentDigestEnv)
		})
		return ref
	}
	return ref + "@" + d
}
