package placement

import (
	"slices"
	"strings"
)

// NormalizeArch maps kernel names (x86_64, aarch64) to the names images use.
func NormalizeArch(a string) string {
	// ref: 27531f794f9c
	a = strings.ToLower(strings.TrimSpace(a))
	switch a {
	case "x86_64":
		return "amd64"
	case "aarch64":
		return "arm64"
	}
	return a
}

// RunsOn reports whether a node of CPU type arch can run an image built for images.
// An unknown side is not evidence of a mismatch, so it passes.
func RunsOn(arch string, images []string) bool {
	arch = NormalizeArch(arch)
	if arch == "" || len(images) == 0 {
		return true
	}
	return slices.ContainsFunc(images, func(i string) bool {
		i = NormalizeArch(i)
		return i == arch || (arch == "amd64" && i == "386") || (arch == "arm64" && i == "arm")
	})
}

// CPUReason says why c cannot run the image of req, or "" when it can or when either side is unknown.
func CPUReason(c Candidate, req Request) string {
	if RunsOn(c.Arch, req.ImageArchs) {
		return ""
	}
	return "CPU type " + NormalizeArch(c.Arch) + " cannot run this image, it is built for " + strings.Join(req.ImageArchs, ", ")
}

// Runnable returns the candidates whose CPU type can run the image of req.
func Runnable(cands []Candidate, req Request) []Candidate {
	return slices.DeleteFunc(slices.Clone(cands), func(c Candidate) bool { return CPUReason(c, req) != "" })
}
