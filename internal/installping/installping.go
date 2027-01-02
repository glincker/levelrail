// Package installping sends the anonymous install ping. The payload is the
// whole contract (docs/install-ping.md); install.sh builds the same JSON.
package installping

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/demo"
	"github.com/glincker/levelrail/internal/version"
)

// Events a ping can carry.
const (
	EventInstall   = "install"
	EventUpgrade   = "upgrade"
	EventHeartbeat = "heartbeat"
	EventUninstall = "uninstall"
)

// Files in the data directory, shared with install.sh.
const (
	IDFile       = "install-ping-id"
	OptOutFile   = "install-ping-off"
	MethodFile   = "install-ping-method"
	LastSentFile = "install-ping-last"
)

// Timeout bounds one send.
const Timeout = 3 * time.Second

// Payload is everything that is ever sent.
type Payload struct {
	InstanceID    string `json:"instance_id"`
	Event         string `json:"event"`
	Version       string `json:"version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	InstallMethod string `json:"install_method"`
}

var (
	idPattern      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	releasePattern = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)
	methods        = map[string]bool{"script": true, "container": true, "binary": true}
)

// Config is what the caller resolved from runtime settings.
type Config struct {
	Enabled  bool
	Endpoint string
}

// Blocked says why nothing may be sent, or "" when sending is allowed.
func Blocked(cfg Config, dataDir, ver string, getenv func(string) string) string {
	// ref: bcf4419a7207
	switch {
	case getenv("DO_NOT_TRACK") == "1":
		return "DO_NOT_TRACK=1"
	case isOff(getenv("LEVELRAIL_TELEMETRY")):
		return "LEVELRAIL_TELEMETRY=off"
	case optedOut(dataDir):
		return "turned off on this host (" + filepath.Join(dataDir, OptOutFile) + ")"
	case !cfg.Enabled:
		return "turned off in settings"
	case inCI(getenv):
		return "running in CI"
	case demo.Enabled(getenv):
		return "demo mode"
	case !isRelease(ver):
		return "not a release build"
	case cfg.Endpoint == "":
		return "no endpoint configured"
	case !validEndpoint(cfg.Endpoint):
		return "endpoint is not an https URL"
	}
	return ""
}

func isOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false":
		return true
	}
	return false
}

func inCI(getenv func(string) string) bool {
	v := strings.TrimSpace(getenv("CI"))
	return v != "" && !isOff(v)
}

func isRelease(v string) bool {
	return releasePattern.MatchString(v) && version.ImageTag(v) != "edge"
}

func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func optedOut(dataDir string) bool {
	_, err := os.Stat(filepath.Join(dataDir, OptOutFile))
	return err == nil
}

// OptOut records the host opt-out that both install.sh and the control plane honour.
func OptOut(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return fmt.Errorf("installping: create data directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, OptOutFile), nil, 0o600); err != nil {
		return fmt.Errorf("installping: write opt-out: %w", err)
	}
	return nil
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path) //nolint:gosec // fixed file names inside the data directory
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// InstanceID returns the stored random id, creating one when missing or
// malformed. Deleting the file resets it.
func InstanceID(dataDir string) (string, error) {
	path := filepath.Join(dataDir, IDFile)
	if id := readTrimmed(path); idPattern.MatchString(id) {
		return id, nil
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("installping: random id: %w", err)
	}
	id := hex.EncodeToString(b)
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("installping: store id: %w", err)
	}
	return id, nil
}

// Method is the install method: what install.sh recorded, else a guess.
func Method(dataDir string, inContainer func() bool) string {
	if m := readTrimmed(filepath.Join(dataDir, MethodFile)); methods[m] {
		return m
	}
	if inContainer() {
		return "container"
	}
	return "binary"
}

// Build assembles the payload for event.
func Build(dataDir, event, ver string, inContainer func() bool) (Payload, error) {
	id, err := InstanceID(dataDir)
	if err != nil {
		return Payload{}, err
	}
	return Payload{
		InstanceID: id, Event: event, Version: ver,
		OS: runtime.GOOS, Arch: runtime.GOARCH,
		InstallMethod: Method(dataDir, inContainer),
	}, nil
}

// Send posts p once. Redirects are not followed.
func Send(ctx context.Context, client *http.Client, endpoint string, p Payload) error {
	body, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("installping: encode: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("installping: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req) //nolint:gosec // operator-configured https endpoint, guarded client
	if err != nil {
		return fmt.Errorf("installping: send: %w", err)
	}
	_ = res.Body.Close()
	if res.StatusCode >= http.StatusMultipleChoices {
		return errors.New("installping: endpoint answered " + res.Status)
	}
	return nil
}
