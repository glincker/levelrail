package gpu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

const (
	toolkitKeyURL = "https://nvidia.github.io/libnvidia-container/gpgkey"
	// ToolkitSigningFingerprint pins NVIDIA's repository signing key; another key is refused.
	ToolkitSigningFingerprint = "C95B321B61E88C1809C4F759DDCAE044F796ECB0"
	toolkitKeyring            = "/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg"
	toolkitSourceList         = "/etc/apt/sources.list.d/nvidia-container-toolkit.list"
	toolkitSource             = "deb [signed-by=" + toolkitKeyring + "] https://nvidia.github.io/libnvidia-container/stable/deb/$(ARCH) /\n"

	binGPG       = "/usr/bin/gpg"
	binApt       = "/usr/bin/apt-get"
	binCtk       = "/usr/bin/nvidia-ctk"
	binSystemctl = "/usr/bin/systemctl"

	maxKeyBytes    = 64 << 10
	keyFetchBudget = 30 * time.Second
)

// SetupHost is the machine the install runs on; tests swap in a fake.
type SetupHost interface {
	Run(ctx context.Context, stdin []byte, name string, args ...string) (string, error)
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte) error
	FetchKey(ctx context.Context) ([]byte, error)
}

// SetupPlan says whether the toolkit can be installed here and what it restarts.
type SetupPlan struct {
	Distro      string   `json:"distro,omitempty"`
	Supported   bool     `json:"supported"`
	Reason      string   `json:"reason,omitempty"`
	Installed   bool     `json:"installed"`
	LiveRestore bool     `json:"live_restore"`
	Warning     string   `json:"warning,omitempty"`
	Steps       []string `json:"steps"`
}

var setupSteps = []string{
	"add NVIDIA's apt repository with its pinned signing key",
	"apt-get install nvidia-container-toolkit",
	"nvidia-ctk runtime configure --runtime=docker",
	"systemctl restart docker",
	"check that Docker lists the nvidia runtime",
}

// PlanSetup reads the host and changes nothing.
func PlanSetup(h SetupHost, runtimeInstalled bool) SetupPlan {
	// ref: 907fb6b5de5b
	p := SetupPlan{Installed: runtimeInstalled, Steps: setupSteps}
	raw, err := h.ReadFile("/etc/os-release")
	if err != nil {
		p.Reason = "the operating system could not be read"
		return p
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, "ID="); ok {
			p.Distro = strings.Trim(v, `"`)
		}
	}
	if cfg, err := h.ReadFile("/etc/docker/daemon.json"); err == nil {
		var daemon struct {
			LiveRestore bool `json:"live-restore"`
		}
		p.LiveRestore = json.Unmarshal(cfg, &daemon) == nil && daemon.LiveRestore
	}
	p.Warning = "Docker restarts, so every app on this server stops briefly."
	if p.LiveRestore {
		p.Warning = "Docker restarts. Live restore is on, so running containers stay up."
	}
	switch {
	case p.Distro != "ubuntu" && p.Distro != "debian":
		p.Reason = "only Ubuntu and Debian are supported, install nvidia-container-toolkit by hand here"
	case runtimeInstalled:
		p.Reason = "the NVIDIA runtime is already registered with Docker"
	default:
		p.Supported = true
	}
	return p
}

// onlyPinnedKey refuses a keyring unless its single primary key is the pinned one: apt trusts every key in it.
func onlyPinnedKey(colons string) error {
	keys, fingerprint := 0, ""
	for line := range strings.SplitSeq(colons, "\n") {
		f := strings.Split(line, ":")
		if f[0] == "pub" {
			keys++
		}
		// The first fpr record belongs to the primary key, later ones to subkeys.
		if fingerprint == "" && f[0] == "fpr" && len(f) > 9 {
			fingerprint = f[9]
		}
	}
	if keys != 1 || fingerprint != ToolkitSigningFingerprint {
		return fmt.Errorf("the downloaded file holds %d keys, the first with fingerprint %q, instead of only the pinned one; nothing was changed", keys, fingerprint)
	}
	return nil
}

// InstallToolkit runs every step and verifies; report is told the step that is starting.
func InstallToolkit(ctx context.Context, h SetupHost, report func(step string), verify func(context.Context) (bool, error)) error {
	report(setupSteps[0])
	key, err := h.FetchKey(ctx)
	if err != nil {
		return fmt.Errorf("download the repository key: %w", err)
	}
	ring, err := h.Run(ctx, key, binGPG, "--dearmor")
	if err != nil {
		return fmt.Errorf("convert the repository key: %w", err)
	}
	// The converted keyring is checked, not the download, because that is the file apt trusts.
	out, err := h.Run(ctx, []byte(ring), binGPG, "--show-keys", "--with-colons")
	if err != nil {
		return fmt.Errorf("read the repository key: %w", err)
	}
	if err := onlyPinnedKey(out); err != nil {
		return err
	}
	if err := h.WriteFile(toolkitKeyring, []byte(ring)); err != nil {
		return err
	}
	if err := h.WriteFile(toolkitSourceList, []byte(toolkitSource)); err != nil {
		return err
	}
	for i, cmd := range [][]string{
		{binApt, "update"},
		{binApt, "install", "-y", "nvidia-container-toolkit"},
		{binCtk, "runtime", "configure", "--runtime=docker"},
		{binSystemctl, "restart", "docker"},
	} {
		report(setupSteps[max(i, 1)])
		if _, err := h.Run(ctx, nil, cmd[0], cmd[1:]...); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(cmd, " "), err)
		}
	}
	report(setupSteps[len(setupSteps)-1])
	ok, err := verify(ctx)
	if err != nil {
		return fmt.Errorf("check the runtime: %w", err)
	}
	if !ok {
		return errors.New("docker does not list the nvidia runtime after the restart")
	}
	return nil
}

// SystemSetupHost is the SetupHost over the real machine.
type SystemSetupHost struct{}

// Run implements SetupHost.
func (SystemSetupHost) Run(ctx context.Context, stdin []byte, name string, args ...string) (string, error) {
	switch name {
	case binGPG, binApt, binCtk, binSystemctl:
	default:
		return "", fmt.Errorf("run %s: not an allowed setup tool", name)
	}
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed binary and arguments
	cmd.Env = []string{"LC_ALL=C", "DEBIAN_FRONTEND=noninteractive", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(stderr.String())
		return "", fmt.Errorf("%w: %s", err, tail[max(len(tail)-600, 0):])
	}
	return stdout.String(), nil
}

// ReadFile implements SetupHost.
func (SystemSetupHost) ReadFile(name string) ([]byte, error) {
	return os.ReadFile(name) //nolint:gosec // fixed paths
}

// WriteFile implements SetupHost.
func (SystemSetupHost) WriteFile(name string, data []byte) error {
	if err := os.WriteFile(name, data, 0o644); err != nil { //nolint:gosec // apt must read these
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

// FetchKey implements SetupHost.
func (SystemSetupHost) FetchKey(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, keyFetchBudget)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, toolkitKeyURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := netguard.NewClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("key download answered %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxKeyBytes))
}
