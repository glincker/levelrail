package secrets

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrKeyPathOutside means a key file path is not under an allowed directory.
var ErrKeyPathOutside = errors.New("secrets: key file path is outside the data and backup directories")

// ErrKeyFileInvalid means a key file could not be read or is not a master key.
var ErrKeyFileInvalid = errors.New("secrets: key file cannot be used")

// Escrow problem codes, fixed strings so a file's content never reaches a response.
const (
	EscrowProblemNotFound   = "not_found"
	EscrowProblemUnreadable = "unreadable"
	EscrowProblemNotAKey    = "not_a_master_key"
	EscrowProblemMismatch   = "fingerprint_mismatch"
	// maxKeyFileBytes only stops a stray huge file being read into memory.
	maxKeyFileBytes = 64 << 10
)

// EscrowReport says whether a key backup exists and matches the active key.
type EscrowReport struct {
	Path              string `json:"path"`
	Exists            bool   `json:"exists"`
	Readable          bool   `json:"readable"`
	Fingerprint       string `json:"fingerprint,omitempty"`
	ActiveFingerprint string `json:"active_fingerprint"`
	Match             bool   `json:"match"`
	Problem           string `json:"problem,omitempty"`
}

// ResolveKeyPath cleans path and requires it to sit under one of roots, also after symlinks resolve.
func ResolveKeyPath(path string, roots []string) (string, error) {
	// ref: 093af6d63e6b
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", ErrKeyPathOutside
	}
	clean := filepath.Clean(path)
	realRoots := resolveRoots(roots)
	if !underAny(clean, roots) && !underAny(clean, realRoots) {
		return "", ErrKeyPathOutside
	}
	realPath, err := filepath.EvalSymlinks(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return clean, nil
		}
		return "", fmt.Errorf("secrets: resolve key file path: %w", err)
	}
	if !underAny(realPath, realRoots) {
		return "", ErrKeyPathOutside
	}
	return realPath, nil
}

func resolveRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		if rr, err := filepath.EvalSymlinks(r); err == nil {
			out = append(out, rr)
		}
	}
	return out
}

func underAny(p string, roots []string) bool {
	for _, r := range roots {
		if r == "" {
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(r), p)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// LoadKeyFile reads a master key file under roots; open unseals it when the file is wrapped.
func LoadKeyFile(path string, roots []string, open func(string) (string, error)) (*MasterKey, error) {
	resolved, err := ResolveKeyPath(path, roots)
	if err != nil {
		return nil, err
	}
	raw, err := readKeyFile(resolved, roots)
	if err != nil {
		return nil, ErrKeyFileInvalid
	}
	plain := string(raw)
	clear(raw)
	if open != nil {
		if plain, err = open(plain); err != nil {
			return nil, fmt.Errorf("%w: cannot be opened", ErrKeyFileInvalid)
		}
	}
	mk, err := LoadMasterKey(plain)
	if err != nil {
		return nil, fmt.Errorf("%w: not a master key", ErrKeyFileInvalid)
	}
	return mk, nil
}

func readKeyFile(resolved string, roots []string) ([]byte, error) {
	// O_NONBLOCK so a FIFO swapped in after the path check cannot hang the open.
	f, err := os.OpenFile(resolved, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // path confined to the data and backup directories by ResolveKeyPath
	if err != nil {
		return nil, fmt.Errorf("secrets: open key file: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := verifyOpenedKeyFile(f, resolved, roots); err != nil {
		return nil, err
	}
	buf, err := io.ReadAll(io.LimitReader(f, maxKeyFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("secrets: read key file: %w", err)
	}
	if len(buf) > maxKeyFileBytes {
		return nil, errors.New("secrets: file is not a master key")
	}
	return buf, nil
}

// verifyOpenedKeyFile refuses non-regular files and a file that is no longer the one inside the roots.
func verifyOpenedKeyFile(f *os.File, resolved string, roots []string) error {
	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("secrets: stat key file: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return errors.New("secrets: key file is not a regular file")
	}
	realPath, err := filepath.EvalSymlinks(resolved)
	if err != nil || !underAny(realPath, resolveRoots(roots)) {
		return ErrKeyPathOutside
	}
	rfi, err := os.Stat(realPath)
	if err != nil || !os.SameFile(fi, rfi) {
		return ErrKeyPathOutside
	}
	return nil
}

// CheckEscrow verifies a key backup exists under roots and carries active's fingerprint. It never returns file content.
func CheckEscrow(path string, roots []string, open func(string) (string, error), active *MasterKey) (EscrowReport, error) {
	rep := EscrowReport{Path: strings.TrimSpace(path), ActiveFingerprint: active.Fingerprint()}
	resolved, err := ResolveKeyPath(path, roots)
	if err != nil {
		return rep, err
	}
	if _, err := os.Stat(resolved); err != nil {
		rep.Problem = EscrowProblemNotFound
		if !errors.Is(err, os.ErrNotExist) {
			rep.Exists, rep.Problem = true, EscrowProblemUnreadable
		}
		return rep, nil
	}
	rep.Exists = true
	mk, err := LoadKeyFile(resolved, roots, open)
	if err != nil {
		rep.Problem = EscrowProblemNotAKey
		return rep, nil
	}
	rep.Readable, rep.Fingerprint = true, mk.Fingerprint()
	rep.Match = rep.Fingerprint == rep.ActiveFingerprint
	if !rep.Match {
		rep.Problem = EscrowProblemMismatch
	}
	return rep, nil
}
