package localmode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// Env names and defaults for the small engine warning.
const (
	EnvEngineMinMemoryMiB = "APP_DEV_ENGINE_MIN_MEMORY_MIB"
	EnvEngineMinCPUs      = "APP_DEV_ENGINE_MIN_CPUS"

	maxEngineInfoBytes = 4 << 20

	defaultEngineMinMemoryMiB = 3584
	defaultEngineMinCPUs      = 2
)

// EngineSize is what the engine says it has. Zero means no answer.
type EngineSize struct {
	MemoryMiB int
	CPUs      int
}

// engineClient talks to the engine on a unix socket only, so it can never reach another engine.
func engineClient(sock string) *http.Client {
	// ref: 412fff1d7491
	sock = strings.TrimPrefix(sock, "unix://")
	return &http.Client{Timeout: dockerDialTimeout + 3*time.Second, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
}

func engineGet(ctx context.Context, sock, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine"+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := engineClient(sock).Do(req)
	if err != nil {
		return nil, fmt.Errorf("engine at %s: %w", sock, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("engine at %s answered %s", sock, resp.Status)
	}
	return resp, nil
}

// PingEngine reports whether the engine on sock answers.
func PingEngine(ctx context.Context, sock string) error {
	resp, err := engineGet(ctx, sock, "/_ping")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// ReadEngineSize reads memory and processors from the engine on sock.
func ReadEngineSize(ctx context.Context, sock string) (EngineSize, error) {
	resp, err := engineGet(ctx, sock, "/info")
	if err != nil {
		return EngineSize{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var info struct {
		MemTotal int64
		NCPU     int
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxEngineInfoBytes)).Decode(&info); err != nil {
		return EngineSize{}, fmt.Errorf("read engine info: %w", err)
	}
	return EngineSize{MemoryMiB: int(info.MemTotal / (1 << 20)), CPUs: info.NCPU}, nil
}

// SizeWarning is one line for an engine under the limits, or "".
func SizeWarning(s EngineSize, kind docker.RuntimeKind, lookupEnv func(string) (string, bool)) string {
	limit := func(name string, def int) int {
		if v, ok := lookupEnv(name); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
				return n
			}
		}
		return def
	}
	mem, cpus := limit(EnvEngineMinMemoryMiB, defaultEngineMinMemoryMiB), limit(EnvEngineMinCPUs, defaultEngineMinCPUs)
	if (s.MemoryMiB == 0 || s.MemoryMiB >= mem) && (s.CPUs == 0 || s.CPUs >= cpus) {
		return ""
	}
	return fmt.Sprintf("warning: the container engine has %d MiB of memory and %d processors, builds may be stopped. %s",
		s.MemoryMiB, s.CPUs, resizeCommand(kind))
}

func resizeCommand(kind docker.RuntimeKind) string {
	switch kind {
	case docker.RuntimeKindColima:
		return "Resize it: colima stop && colima start --memory 6 --cpu 4"
	case docker.RuntimeKindPodman:
		return "Resize it: podman machine stop && podman machine set --memory 6144 --cpus 4 && podman machine start"
	case docker.RuntimeKindLima:
		return "Resize it with: limactl edit <name> --memory 6 --cpus 4"
	case docker.RuntimeKindDockerDesktop, docker.RuntimeKindRancherDesktop, docker.RuntimeKindOrbStack:
		return "Resize it in the engine app's settings."
	}
	return "Give the engine more memory in its settings."
}
