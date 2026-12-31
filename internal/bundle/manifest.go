// Package bundle builds and verifies the offline install bundle: one tar with
// the release binaries, their signed checksums, install.sh and the container
// images, all pinned by digest.
package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Fixed names inside the tar. The shell installer reads the same names.
const (
	ManifestName  = "manifest.json"
	ChecksumsName = "checksums.txt"
	SigBundleName = "checksums.txt.sigstore.json"
	AttestName    = "levelrail.intoto.jsonl"
	InstallName   = "install.sh"
	BinDir        = "bin"
	ImagesDir     = "images"
	// SchemaVersion bumps when the manifest layout changes incompatibly.
	SchemaVersion = 1
)

var digestRe = lazyre.New(`^sha256:[0-9a-f]{64}$`)

// File is one payload file and its SHA-256, relative to the tar root.
type File struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// Image is one container image for one architecture. Digest is the registry
// digest it was pulled by, ID the local image id that docker load must yield.
type Image struct {
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
	Arch   string `json:"arch"`
	ID     string `json:"id"`
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// Manifest describes a bundle. It carries no secrets.
type Manifest struct {
	Schema    int      `json:"schema"`
	Version   string   `json:"version"`
	Arch      []string `json:"arch"`
	Templates []string `json:"templates"`
	Images    []Image  `json:"images"`
	Files     []File   `json:"files"`
}

// Validate rejects a manifest that is unpinned, unsafe or inconsistent.
func (m *Manifest) Validate() error {
	// ref: e88e75a21cf8
	if m.Schema != SchemaVersion {
		return fmt.Errorf("bundle manifest schema %d is not supported by this tool (want %d)", m.Schema, SchemaVersion)
	}
	if m.Version == "" || len(m.Arch) == 0 {
		return errors.New("bundle manifest names no version or architecture")
	}
	for _, f := range m.Files {
		if err := checkRel(f.Path); err != nil {
			return err
		}
		if !hexRe.MatchString(f.SHA256) {
			return fmt.Errorf("bundle manifest: %s has no valid sha256", f.Path)
		}
	}
	for _, im := range m.Images {
		if !digestRe.MatchString(im.Digest) {
			return fmt.Errorf("bundle manifest: image %s is not pinned by digest", im.Ref)
		}
		if !digestRe.MatchString(im.ID) {
			return fmt.Errorf("bundle manifest: image %s has no image id", im.Ref)
		}
		if !hexRe.MatchString(im.SHA256) {
			return fmt.Errorf("bundle manifest: image file %s has no sha256", im.File)
		}
		if err := checkRel(im.File); err != nil {
			return err
		}
	}
	for _, a := range m.Arch {
		if _, err := binaryPath(m, a); err != nil {
			return err
		}
	}
	return nil
}

var hexRe = lazyre.New(`^[0-9a-f]{64}$`)

func binaryPath(m *Manifest, arch string) (string, error) {
	want := path.Join(BinDir, BinaryAsset(arch))
	for _, f := range m.Files {
		if f.Path == want {
			return want, nil
		}
	}
	return "", fmt.Errorf("bundle is missing %s listed for architecture %s", want, arch)
}

// BinaryAsset is the release asset name of the control plane binary.
func BinaryAsset(arch string) string { return "levelrail-linux-" + arch }

// checkRel refuses absolute paths, parent references and odd characters.
func checkRel(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return fmt.Errorf("unsafe path in bundle: %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return fmt.Errorf("unsafe path in bundle: %q", p)
		}
	}
	return nil
}

// Encode writes the manifest as indented JSON with sorted entries, the exact
// layout install.sh parses line by line.
func (m *Manifest) Encode() ([]byte, error) {
	sort.Slice(m.Files, func(i, j int) bool { return m.Files[i].Path < m.Files[j].Path })
	sort.Slice(m.Images, func(i, j int) bool {
		if m.Images[i].Ref != m.Images[j].Ref {
			return m.Images[i].Ref < m.Images[j].Ref
		}
		return m.Images[i].Arch < m.Images[j].Arch
	})
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode bundle manifest: %w", err)
	}
	return append(b, '\n'), nil
}

// ReadManifest parses and validates a manifest file.
func ReadManifest(p string) (*Manifest, error) {
	b, err := os.ReadFile(p) //nolint:gosec // path is inside the extraction directory
	if err != nil {
		return nil, fmt.Errorf("read bundle manifest: %w", err)
	}
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("parse bundle manifest: %w", err)
	}
	return &m, m.Validate()
}

// HashFile returns the hex SHA-256 of a file.
func HashFile(p string) (string, error) {
	f, err := os.Open(p) //nolint:gosec // caller passes a path under its own directory
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
