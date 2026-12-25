// Package localmode holds the pieces shared by the CLI's dev verb and the control plane's local-instance behavior.
package localmode

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// EnvEnabled turns a control plane into a loopback-only local instance.
	EnvEnabled = "APP_LOCAL_MODE"
	// EnvSupervised tells the control plane a parent will relaunch it after a reset exit.
	EnvSupervised = "APP_RESTART_SUPERVISED"

	resetMarkerName    = ".reset-requested"
	adminFileName      = "local-admin.json"
	instanceMarkerName = "local-instance"
	setupTokenName     = "setup-token"
	stateFileName      = "local-state.json"
)

// Enabled reports whether getenv says this process is a local instance.
func Enabled(getenv func(string) string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv(EnvEnabled))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// ResetMarkerPath is the file whose presence asks the supervisor to wipe the data dir on the next relaunch.
func ResetMarkerPath(dataDir string) string { return filepath.Join(dataDir, resetMarkerName) }

// AdminFilePath is where the generated admin credential is kept, mode 0600.
func AdminFilePath(dataDir string) string { return filepath.Join(dataDir, adminFileName) }

// markerPath marks a data dir as created by a local instance, so reset may wipe it.
func markerPath(dataDir string) string { return filepath.Join(dataDir, instanceMarkerName) }

// SetupTokenPath is the control plane's one-time first-admin token inside dataDir.
func SetupTokenPath(dataDir string) string { return filepath.Join(dataDir, setupTokenName) }

// MakeDataDir creates dataDir and calls protect to limit a new or empty one to this user. A folder
// already in use keeps its permissions, since others may rely on what else it holds.
func MakeDataDir(dataDir string, protect func(path string) error) error {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return fmt.Errorf("localmode: create data dir: %w", err)
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return fmt.Errorf("localmode: read data dir: %w", err)
	}
	if !onlyPortChoice(entries) {
		return nil
	}
	if err := protect(dataDir); err != nil {
		return fmt.Errorf("localmode: protect data dir: %w", err)
	}
	return nil
}

// MarkInstance records that dataDir belongs to a local instance.
func MarkInstance(dataDir string) error {
	if err := os.WriteFile(markerPath(dataDir), []byte("local\n"), 0o600); err != nil {
		return fmt.Errorf("localmode: write instance marker: %w", err)
	}
	return nil
}

// StateFilePath is where the running supervisor records its pid and URLs.
func StateFilePath(dataDir string) string { return filepath.Join(dataDir, stateFileName) }

// RequestReset drops the reset marker.
func RequestReset(dataDir string) error {
	if err := os.WriteFile(ResetMarkerPath(dataDir), []byte("reset\n"), 0o600); err != nil {
		return fmt.Errorf("localmode: write reset marker: %w", err)
	}
	return nil
}

// ResetRequested reports whether a reset marker is present.
func ResetRequested(dataDir string) bool {
	_, err := os.Stat(ResetMarkerPath(dataDir))
	return err == nil
}

// Wipe removes everything inside dataDir but keeps the directory itself; it refuses a non-empty directory a local instance did not create.
func Wipe(dataDir string) error {
	if strings.TrimSpace(dataDir) == "" || dataDir == filepath.Dir(dataDir) {
		return fmt.Errorf("localmode: refusing to wipe %q", dataDir)
	}
	entries, err := os.ReadDir(dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("localmode: read data dir: %w", err)
	}
	_, markErr := os.Stat(markerPath(dataDir))
	_, adminErr := os.Stat(AdminFilePath(dataDir))
	if markErr != nil && adminErr != nil && !onlyPortChoice(entries) {
		return fmt.Errorf("localmode: %q was not created by a local instance, refusing to wipe it", dataDir)
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dataDir, e.Name())); err != nil {
			return fmt.Errorf("localmode: remove %s: %w", e.Name(), err)
		}
	}
	return nil
}

// onlyPortChoice is true for a folder holding nothing but ports saved before a first start.
func onlyPortChoice(entries []os.DirEntry) bool {
	return len(entries) == 0 || (len(entries) == 1 && entries[0].Name() == portsFileName)
}

// ValidateListenAddr rejects a dashboard listen address that is reachable beyond this machine.
func ValidateListenAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("localmode: listen address %q: %w", addr, err)
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("localmode: listen address %q is not loopback; a local instance only binds 127.0.0.1", addr)
}

// DashboardURL is the dashboard address for a loopback port.
func DashboardURL(port int) string { return "http://localhost:" + strconv.Itoa(port) }

// AppURL is the address of an app served on host by an HTTP ingress listening on httpPort.
func AppURL(host string, httpPort int) string {
	if httpPort == 80 {
		return "http://" + host
	}
	return "http://" + host + ":" + strconv.Itoa(httpPort)
}
