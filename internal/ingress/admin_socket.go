package ingress

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// AdminSocketDirName holds the proxy admin socket inside the data directory.
	AdminSocketDirName = "ingress-admin"
	// AdminOff turns the admin endpoint off.
	AdminOff = "off"

	adminSocketName = "admin.sock"
	// maxSocketPath is the shortest sun_path limit among supported systems, without its NUL.
	maxSocketPath = 103
)

// PrepareAdminSocket makes an owner-only directory in dataDir and returns the admin listen address
// for a 0600 socket there. It proves the filesystem can hold such a socket first, because a listener
// that fails later would take every route down with it.
func PrepareAdminSocket(dataDir string) (string, error) {
	// ref: c867f8c3cbfe
	if runtime.GOOS == "windows" {
		return "", errors.New("ingress: owner-only admin sockets are not supported on windows")
	}
	base, err := filepath.Abs(dataDir)
	if err != nil {
		return "", fmt.Errorf("ingress: admin socket path: %w", err)
	}
	dir := filepath.Join(base, AdminSocketDirName)
	path := filepath.Join(dir, adminSocketName)
	// The proxy reads "|" as a mode separator and braces as placeholders.
	if len(path) > maxSocketPath || strings.ContainsAny(path, "|{}") {
		return "", fmt.Errorf("ingress: admin socket path %q is too long or has unsupported characters", path)
	}
	if err := prepareSocketDir(dir); err != nil {
		return "", err
	}
	if fi, err := os.Lstat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		return "", errors.New("ingress: admin socket dir cannot be made owner-only on this filesystem")
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket == 0 {
		return "", fmt.Errorf("ingress: %s exists and is not a socket", path)
	}
	if err := probeSocket(filepath.Join(dir, "probe.sock")); err != nil {
		return "", err
	}
	return "unix/" + path + "|0600", nil
}

func probeSocket(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("ingress: admin socket probe: %w", err)
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		return fmt.Errorf("ingress: admin socket probe: %w", err)
	}
	defer func() { _ = ln.Close() }()
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("ingress: admin socket probe: %w", err)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("ingress: admin socket probe: %w", err)
	}
	if fi.Mode().Perm() != 0o600 {
		return errors.New("ingress: admin socket cannot be made owner-only on this filesystem")
	}
	return nil
}

// SetAdminListen sets the admin endpoint a restored snapshot uses in place of the one it was saved with.
func (d *Driver) SetAdminListen(listen string) {
	d.mu.Lock()
	d.adminListen = listen
	d.mu.Unlock()
}

// withAdmin replaces the admin section of a saved config; an equal section leaves the bytes untouched,
// so an identical first reconcile is still skipped.
func withAdmin(cfg []byte, listen string) ([]byte, error) {
	want, err := json.Marshal(newAdminConfig(listen))
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(cfg, &doc); err != nil {
		return nil, err
	}
	if bytes.Equal(doc["admin"], want) {
		return cfg, nil
	}
	doc["admin"] = want
	return json.Marshal(doc)
}
