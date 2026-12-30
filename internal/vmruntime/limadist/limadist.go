// Package limadist downloads and installs the pinned Lima release the managed VM runs on.
package limadist

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Version is the pinned Lima release. Change it together with the checksums below.
const Version = "2.3.2"

const (
	// EnvBaseURL points the download at a mirror. The checksum stays compiled in.
	EnvBaseURL = "APP_LIMA_DOWNLOAD_BASE"
	// EnvFile names an already downloaded archive, for a Mac that cannot reach any source.
	EnvFile = "APP_LIMA_DOWNLOAD_FILE"
	// EnvTimeout bounds a whole download.
	EnvTimeout = "APP_LIMA_DOWNLOAD_TIMEOUT"
	// EnvStall bounds the wait for the next bytes.
	EnvStall = "APP_LIMA_DOWNLOAD_STALL_TIMEOUT"

	defaultBaseURL = "https://github.com/lima-vm/lima/releases/download"

	distDir    = "limactl-dist"
	limactlRel = "bin/limactl"
	dirMode    = 0o700
)

// Asset is one release archive with the values it must match.
type Asset struct {
	Name   string
	SHA256 string
	Size   int64
}

// From the SHA256SUMS file of the pinned release.
var assets = map[string]Asset{
	"arm64": {Name: "lima-" + Version + "-Darwin-arm64.tar.gz", SHA256: "40fcf4757d218735382c25ac69b82eb6cff87e85f55eb476352372080d92cf51", Size: 53190364},
	"amd64": {Name: "lima-" + Version + "-Darwin-x86_64.tar.gz", SHA256: "ee8fdd7001c04ae27056b212cef451a5453fa9533858a2d74773dc8a179f9f6f", Size: 39772557},
}

// AssetFor returns the pinned macOS archive for a Go architecture name.
func AssetFor(goarch string) (Asset, error) {
	// ref: 47ffef30b2ae
	a, ok := assets[goarch]
	if !ok {
		return Asset{}, fmt.Errorf("no pinned Lima download for %s/%s", runtime.GOOS, goarch)
	}
	return a, nil
}

// Source says where a limactl was found.
type Source string

// Sources, in the order Find tries them.
const (
	SourceManaged Source = "managed"
	SourcePath    Source = "path"
)

// ErrNotFound means there is no limactl anywhere Find looks.
var ErrNotFound = errors.New("limactl not found")

// PinnedPath is where Install puts the pinned limactl.
func PinnedPath(dataDir string) string {
	return filepath.Join(dataDir, distDir, Version, filepath.FromSlash(limactlRel))
}

// PartPath is the partial download, kept until the install finished so it can resume.
func PartPath(dataDir string, a Asset) string {
	return filepath.Join(dataDir, distDir, a.Name+".part")
}

// Find prefers a limactl in the data folder (placed by hand, then the pinned download, then an
// older download so an app update never loses a working one) and falls back to PATH.
func Find(dataDir string, lookPath func(string) (string, error)) (string, Source, error) {
	candidates := []string{filepath.Join(dataDir, filepath.FromSlash(limactlRel)), PinnedPath(dataDir)}
	for _, v := range installedVersions(dataDir) {
		candidates = append(candidates, filepath.Join(dataDir, distDir, v, filepath.FromSlash(limactlRel)))
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p, SourceManaged, nil
		}
	}
	if p, err := lookPath("limactl"); err == nil {
		return p, SourcePath, nil
	}
	return "", "", ErrNotFound
}

// installedVersions lists finished downloads, newest first. Staging folders are not versions.
func installedVersions(dataDir string) []string {
	entries, err := os.ReadDir(filepath.Join(dataDir, distDir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && parseVersion(e.Name()) != nil {
			out = append(out, e.Name())
		}
	}
	slices.SortFunc(out, func(a, b string) int { return slices.Compare(parseVersion(b), parseVersion(a)) })
	return out
}

func parseVersion(s string) []int {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}
