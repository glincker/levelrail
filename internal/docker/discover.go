package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SourceDockerContext marks an engine taken from the active Docker CLI context.
const SourceDockerContext = "docker context"

// DefaultContext is the Docker CLI context that means the standard socket.
const DefaultContext = "default"

// ContextName is the Docker context in use: DOCKER_CONTEXT, else the one saved by
// `docker context use`. Empty when none is set.
func ContextName(lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error)) string {
	get := func(k string) string { v, _ := lookupEnv(k); return strings.TrimSpace(v) }
	if name := get("DOCKER_CONTEXT"); name != "" {
		return name
	}
	dir := configDir(get)
	if dir == "" {
		return ""
	}
	var cfg struct {
		CurrentContext string `json:"currentContext"`
	}
	raw, err := readFile(filepath.Join(dir, "config.json"))
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		return ""
	}
	return cfg.CurrentContext
}

func configDir(get func(string) string) string {
	if dir := get("DOCKER_CONFIG"); dir != "" {
		return dir
	}
	if home := get("HOME"); home != "" {
		return filepath.Join(home, ".docker")
	}
	return ""
}

// ContextHost returns the local engine of the active Docker context, or "" for the default
// context, a remote (ssh, tcp) one, or unreadable files.
func ContextHost(lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error)) string {
	// ref: 47217e348e78
	get := func(k string) string { v, _ := lookupEnv(k); return strings.TrimSpace(v) }
	dir := configDir(get)
	if dir == "" {
		return ""
	}
	name := ContextName(lookupEnv, readFile)
	if name == "" || name == DefaultContext {
		return ""
	}
	// The CLI names each context's directory after the SHA-256 of its name.
	sum := sha256.Sum256([]byte(name))
	raw, err := readFile(filepath.Join(dir, "contexts", "meta", hex.EncodeToString(sum[:]), "meta.json"))
	if err != nil {
		return ""
	}
	var meta struct {
		Endpoints map[string]struct {
			Host string `json:"Host"`
		} `json:"Endpoints"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return ""
	}
	host := meta.Endpoints["docker"].Host
	if !strings.HasPrefix(host, "unix://") && !strings.HasPrefix(host, "npipe://") {
		return ""
	}
	return host
}

// SocketCandidates lists well-known engine socket paths in preference order. Explicit
// settings and the Docker context are the caller's to check first.
func SocketCandidates(lookupEnv func(string) (string, bool), goos string) []string {
	get := func(k string) string { v, _ := lookupEnv(k); return strings.TrimSpace(v) }
	var runtimeDirs, perUser []string
	if xdg := get("XDG_RUNTIME_DIR"); xdg != "" {
		runtimeDirs = append(runtimeDirs, filepath.Join(xdg, "docker.sock"), filepath.Join(xdg, "podman", "podman.sock"))
	}
	if uid := os.Getuid(); uid > 0 {
		runtimeDirs = append(runtimeDirs,
			fmt.Sprintf("/run/user/%d/docker.sock", uid),
			fmt.Sprintf("/run/user/%d/podman/podman.sock", uid),
		)
	}
	home := get("HOME")
	if home != "" {
		perUser = append(perUser,
			filepath.Join(home, ".docker", "run", "docker.sock"),
			filepath.Join(home, ".docker", "desktop", "docker.sock"),
			filepath.Join(home, ".colima", "default", "docker.sock"),
			filepath.Join(home, ".orbstack", "run", "docker.sock"),
			filepath.Join(home, ".rd", "docker.sock"),
		)
	}
	if goos != "darwin" {
		// Rootless and per-user engines win over the rootful default.
		return append(append(runtimeDirs, perUser...), "/run/podman/podman.sock", "/var/run/docker.sock")
	}
	out := append([]string{"/var/run/docker.sock"}, perUser...)
	if home != "" {
		out = append(out, limaSockets(home)...)
	}
	out = append(out, podmanMachineSockets(home, get("TMPDIR"))...)
	return append(append(out, runtimeDirs...), "/run/podman/podman.sock")
}

// limaSockets lists each Lima instance's Docker socket, sorted by instance
// name; Lima names the directory after the instance so it cannot be a fixed path.
func limaSockets(home string) []string {
	return globSockets(filepath.Join(home, ".lima", "*", "sock", "docker.sock"))
}

// podmanMachineSockets covers the API socket locations of Podman 4 and 5 machines on macOS.
func podmanMachineSockets(home, tmp string) []string {
	var out []string
	if home != "" {
		base := filepath.Join(home, ".local", "share", "containers", "podman", "machine")
		out = append(out, filepath.Join(base, "podman.sock"))
		out = append(out, globSockets(filepath.Join(base, "*", "podman.sock"))...)
	}
	if tmp != "" {
		out = append(out, globSockets(filepath.Join(tmp, "podman", "*-api.sock"))...)
	}
	return out
}

func globSockets(pattern string) []string {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	return matches
}
