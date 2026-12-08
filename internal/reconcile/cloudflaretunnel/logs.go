package cloudflaretunnel

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
)

const (
	logsDefaultEnv = "APP_CLOUDFLARED_LOGS_LINES"
	logsMaxEnv     = "APP_CLOUDFLARED_LOGS_MAX_LINES"

	defaultLogsLines = 200
	defaultLogsMax   = 1000

	redacted = "[redacted]"
)

// ErrLogsUnsupported means the runtime cannot read container output.
var ErrLogsUnsupported = errors.New("container logs are not supported by this runtime")

var (
	// Tunnel tokens and JWTs are base64 JSON, so both start with "eyJ".
	encodedTokenPattern = regexp.MustCompile(`eyJ[A-Za-z0-9+/_.=-]{16,}`)
	namedTokenPattern   = regexp.MustCompile(`(?i)(TUNNEL_TOKEN[=:]\s*|--token[= ]\s*|"TunnelSecret"\s*:\s*")[^\s"']+`)
)

// RedactLogs removes the tunnel token, and anything shaped like one, from connector output.
func RedactLogs(s string, secrets ...string) string {
	// ref: 3860f4bcb09e
	for _, v := range secrets {
		if v = strings.TrimSpace(v); v != "" {
			s = strings.ReplaceAll(s, v, redacted)
		}
	}
	s = namedTokenPattern.ReplaceAllString(s, "${1}"+redacted)
	s = encodedTokenPattern.ReplaceAllString(s, redacted)
	return secretmask.Mask(s)
}

// Logs returns recent redacted connector output. found is false when this install has no connector container.
func Logs(ctx context.Context, runtime docker.Runtime, prefix string, lines int, secrets ...string) (out string, found bool, err error) {
	tailer, ok := runtime.(logTailer)
	if !ok {
		return "", false, ErrLogsUnsupported
	}
	name := ContainerName(prefix)
	state, err := runtime.InspectByName(ctx, name)
	if err != nil {
		return "", false, fmt.Errorf("cloudflare-tunnel: inspect %q: %w", name, err)
	}
	// A container that only shares the name is not ours to read.
	if state == nil || state.Labels[roleLabelKey] != roleLabelValue {
		return "", false, nil
	}
	if lines <= 0 {
		lines = envInt(logsDefaultEnv, defaultLogsLines)
	}
	lines = min(lines, envInt(logsMaxEnv, defaultLogsMax))
	raw, err := tailer.TailLogs(ctx, name, lines)
	if err != nil {
		return "", true, fmt.Errorf("cloudflare-tunnel: read logs: %w", err)
	}
	return RedactLogs(raw, secrets...), true, nil
}
