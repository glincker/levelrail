package localmode

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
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
	// ReadFile reads the Docker context files; nil skips the context lookup.
	ReadFile func(path string) ([]byte, error)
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
		GOOS:     goos,
		ReadFile: os.ReadFile,
	}
}

// ErrDockerUnreachable is returned when no candidate socket accepts a connection.
var ErrDockerUnreachable = errors.New("docker is not reachable")

// DockerSocketCandidates lists engine sockets in preference order: explicit settings,
// the active Docker context, then the shared well-known paths.
func DockerSocketCandidates(env DockerEnv) []string {
	var out []string
	add := func(p string) {
		p = strings.TrimPrefix(strings.TrimSpace(p), "unix://")
		if p != "" && !strings.Contains(p, "://") && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	lookup := func(k string) (string, bool) { v := env.Getenv(k); return v, v != "" }
	add(env.Getenv("APP_CONTAINER_RUNTIME_SOCKET"))
	add(env.Getenv("DOCKER_HOST"))
	if env.ReadFile != nil && env.Getenv("DOCKER_HOST") == "" {
		add(docker.ContextHost(lookup, env.ReadFile))
	}
	for _, p := range docker.SocketCandidates(lookup, env.GOOS) {
		add(p)
	}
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
	// A named engine is used or nothing is: another one would get the apps without anyone asking.
	if host, set, err := namedEngine(env); set {
		return host, err
	}
	if env.GOOS == "windows" {
		return detectWindowsEngine(env)
	}
	var tried []string
	candidates := DockerSocketCandidates(env)
	for _, p := range candidates {
		if !env.Exists(p) {
			continue
		}
		if err := env.Dial(p); err != nil {
			tried = append(tried, fmt.Sprintf("%s (%v)", p, err))
			continue
		}
		return p, nil
	}
	return "", fmt.Errorf("%w: %s Looked for: %s", ErrDockerUnreachable, DockerFix(env.GOOS, tried), strings.Join(candidates, ", "))
}

// DockerFix is the one-line next step for an operator whose Docker is not reachable.
func DockerFix(goos string, tried []string) string {
	var fix string
	switch goos {
	case "darwin":
		// The CLI appends the VM and remote server options, so they are not repeated here.
		fix = "no container engine answered: start one (Colima with 'colima start', Podman with 'podman machine start', " +
			"Rancher Desktop or Docker Desktop)"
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
	return fix + ". To use another socket set DOCKER_HOST or a Docker context."
}

// namedEngine resolves an engine the environment names. set is false when it names none.
func namedEngine(env DockerEnv) (host string, set bool, err error) {
	saved := false
	fail := func(key, value, why string) (string, bool, error) {
		if saved {
			return "", true, fmt.Errorf("%w: the docker context %q, chosen with `docker context use`, %s. Start it, or run `docker context use default`; no other engine is used", ErrDockerUnreachable, value, why)
		}
		return "", true, fmt.Errorf("%w: %s=%s %s. Fix it or unset it; no other engine is used", ErrDockerUnreachable, key, value, why)
	}
	key, value, resolved := "", "", ""
	for _, k := range []string{"APP_CONTAINER_RUNTIME_SOCKET", "DOCKER_HOST"} {
		if v := strings.TrimSpace(env.Getenv(k)); v != "" {
			key, value, resolved = k, v, v
			break
		}
	}
	// Docker ignores the context when DOCKER_HOST is set.
	if key == "" {
		lookup := func(k string) (string, bool) { v := env.Getenv(k); return v, v != "" }
		explicit := strings.TrimSpace(env.Getenv("DOCKER_CONTEXT"))
		name := explicit
		if name == "" && env.ReadFile != nil {
			name = strings.TrimSpace(docker.ContextName(lookup, env.ReadFile))
			saved = true
		}
		// A saved "default" is Docker's own starting state; typed in the environment it is a choice.
		if name == "" || (name == docker.DefaultContext && explicit == "") {
			return "", false, nil
		}
		key, value = "DOCKER_CONTEXT", name
		switch {
		case name == docker.DefaultContext && env.GOOS == "windows":
			resolved = docker.WindowsPipes[0]
		case name == docker.DefaultContext:
			resolved = "unix:///var/run/docker.sock"
		case env.ReadFile != nil:
			resolved = docker.ContextHost(lookup, env.ReadFile)
		}
		if resolved == "" {
			return fail(key, value, "names no context with a local engine")
		}
	}
	if env.GOOS == "windows" {
		if strings.HasPrefix(resolved, "npipe://") {
			if derr := env.Dial(resolved); derr != nil {
				return fail(key, value, "does not answer ("+derr.Error()+")")
			}
		}
		return resolved, true, nil
	}
	path := strings.TrimPrefix(resolved, "unix://")
	if strings.Contains(path, "://") {
		return fail(key, value, "is not a local socket")
	}
	if !env.Exists(path) {
		return fail(key, value, "has no socket there")
	}
	if derr := env.Dial(path); derr != nil {
		return fail(key, value, "does not answer ("+derr.Error()+")")
	}
	return path, true, nil
}
