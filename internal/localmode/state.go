package localmode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Admin is the generated sign-in for a local instance.
type Admin struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoadAdmin reads the credential older local instances generated; ok is false when there is none.
func LoadAdmin(dataDir string) (a Admin, ok bool, err error) {
	raw, err := os.ReadFile(AdminFilePath(dataDir)) //nolint:gosec // path is under the operator's own data dir
	if errors.Is(err, os.ErrNotExist) {
		return Admin{}, false, nil
	}
	if err != nil {
		return Admin{}, false, fmt.Errorf("localmode: read admin file: %w", err)
	}
	if jerr := json.Unmarshal(raw, &a); jerr != nil || a.Password == "" {
		return Admin{}, false, nil
	}
	return a, true, nil
}

// SetupLink is the dashboard link that creates the first admin, or "" once one exists.
func SetupLink(dataDir, dashboard string) string {
	raw, err := os.ReadFile(SetupTokenPath(dataDir)) //nolint:gosec // path is under the operator's own data dir
	token := strings.TrimSpace(string(raw))
	if err != nil || token == "" {
		return ""
	}
	return dashboard + "/login#setup=" + token
}

// State is what a running supervisor records so stop and status can find it.
type State struct {
	PID int `json:"pid"`
	// ChildPID is the control plane process, 0 while it is not running.
	ChildPID  int       `json:"child_pid,omitempty"`
	DataDir   string    `json:"data_dir"`
	Dashboard string    `json:"dashboard_url"`
	HTTPPort  int       `json:"http_port"`
	HTTPSPort int       `json:"https_port"`
	Started   time.Time `json:"started"`
	// PortChange marks a supervisor that can move ports while running.
	PortChange bool `json:"port_change,omitempty"`
	// Container is the control plane's container name when it runs in Docker, on the engine at Engine.
	Container string `json:"container,omitempty"`
	Engine    string `json:"engine,omitempty"`
	// PublisherID is the container that publishes the loopback ports, empty while it is not running.
	PublisherID string `json:"publisher_id,omitempty"`
}

// WriteState records st in its data dir.
func WriteState(st State) error {
	out, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("localmode: encode state: %w", err)
	}
	if err := os.WriteFile(StateFilePath(st.DataDir), out, 0o600); err != nil {
		return fmt.Errorf("localmode: write state: %w", err)
	}
	return nil
}

// ReadState loads the state recorded in dataDir; ok is false when none exists.
func ReadState(dataDir string) (st State, ok bool, err error) {
	raw, err := os.ReadFile(StateFilePath(dataDir)) //nolint:gosec // path is under the operator's own data dir
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, fmt.Errorf("localmode: read state: %w", err)
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, false, fmt.Errorf("localmode: decode state: %w", err)
	}
	return st, true, nil
}

// ClearState removes the state file.
func ClearState(dataDir string) {
	_ = os.Remove(StateFilePath(dataDir))
}
