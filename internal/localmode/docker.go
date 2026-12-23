package localmode

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

const dockerDialTimeout = 2 * time.Second

// DockerEnv is the slice of the process environment socket detection reads.
type DockerEnv struct {
	Getenv func(string) string
	Exists func(path string) bool
	Dial   func(socketPath string) error
	GOOS   string
}

// RealDockerEnv is DockerEnv backed by the running process.
func RealDockerEnv(goos string) DockerEnv {
	return DockerEnv{
		Getenv: os.Getenv,
		Exists: func(p string) bool { _, err := os.Stat(p); return err == nil },
		Dial: func(p string) error {
			if strings.HasPrefix(p, "npipe://") {
				if !docker.PipeReachable(p) {
					return errors.New("no engine is listening")
				}
				return nil
			}
			c, err := (&net.Dialer{Timeout: dockerDialTimeout}).DialContext(context.Background(), "unix", p)
			if err != nil {
				return err //nolint:wrapcheck // wrapped by the caller with the socket path
			}
			return c.Close()
		},
		GOOS: goos,
	}
}

// ErrDockerUnreachable is returned when no candidate socket accepts a connection.
var ErrDockerUnreachable = errors.New("docker is not reachable")

// DockerSocketCandidates lists engine sockets in preference order: explicit settings first,
// then Docker Desktop's per-user sockets, then the system default.
func DockerSocketCandidates(env DockerEnv) []string {
	var out []string
	add := func(p string) {
		p = strings.TrimPrefix(strings.TrimSpace(p), "unix://")
		if p != "" && !strings.Contains(p, "://") {
			out = append(out, p)
		}
	}
	add(env.Getenv("APP_CONTAINER_RUNTIME_SOCKET"))
	add(env.Getenv("DOCKER_HOST"))
	if home := strings.TrimSpace(env.Getenv("HOME")); home != "" {
		add(filepath.Join(home, ".docker", "run", "docker.sock"))
		add(filepath.Join(home, ".docker", "desktop", "docker.sock"))
		add(filepath.Join(home, ".colima", "default", "docker.sock"))
		add(filepath.Join(home, ".rd", "docker.sock"))
		// OrbStack keeps its socket here and does not always repoint /var/run/docker.sock.
		add(filepath.Join(home, ".orbstack", "run", "docker.sock"))
	}
	if xdg := strings.TrimSpace(env.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		add(filepath.Join(xdg, "docker.sock"))
	}
	add("/var/run/docker.sock")
	return out
}

// detectWindowsEngine returns a full host URL; an explicit setting is never second guessed.
func detectWindowsEngine(env DockerEnv) (string, error) {
	for _, key := range []string{"APP_CONTAINER_RUNTIME_SOCKET", "DOCKER_HOST"} {
		h := strings.TrimSpace(env.Getenv(key))
		if h == "" {
			continue
		}
		if strings.HasPrefix(h, "npipe://") {
			if err := env.Dial(h); err != nil {
				return "", fmt.Errorf("%w: %s=%s: %w. %s", ErrDockerUnreachable, key, h, err, DockerFix(env.GOOS, nil))
			}
		}
		return h, nil
	}
	for _, h := range docker.WindowsPipes {
		if env.Dial(h) == nil {
			return h, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrDockerUnreachable, DockerFix(env.GOOS, nil))
}

// DetectDocker returns the first socket that exists and accepts a connection.
// On Windows the result is a host URL such as npipe:////./pipe/docker_engine.
func DetectDocker(env DockerEnv) (string, error) {
	if env.GOOS == "windows" {
		return detectWindowsEngine(env)
	}
	var tried []string
	for _, p := range DockerSocketCandidates(env) {
		if !env.Exists(p) {
			continue
		}
		if err := env.Dial(p); err != nil {
			tried = append(tried, fmt.Sprintf("%s (%v)", p, err))
			continue
		}
		return p, nil
	}
	return "", fmt.Errorf("%w: %s", ErrDockerUnreachable, DockerFix(env.GOOS, tried))
}

// DockerFix is the one-line next step for an operator whose Docker is not reachable.
func DockerFix(goos string, tried []string) string {
	var fix string
	switch goos {
	case "darwin":
		fix = "start Docker Desktop (or Colima / Rancher Desktop) and wait for the whale icon to settle"
	case "linux":
		fix = "start the daemon with 'sudo systemctl start docker' and make sure your user is in the docker group"
	case "windows":
		fix = "no container engine answered on a named pipe: run 'podman machine start', or start Rancher Desktop " +
			"with the dockerd (moby) engine, or Docker Desktop (Linux containers)"
	default:
		fix = "start Docker and make sure its socket is reachable"
	}
	if len(tried) > 0 {
		fix += "; sockets found but refusing connections: " + strings.Join(tried, ", ")
	}
	return fix + ". To use another socket set DOCKER_HOST."
}
