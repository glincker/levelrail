package database

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/docker"
)

// EnvOomScoreAdj biases the kernel OOM killer away from databases; 0 disables it.
// A runtime that refuses a negative value gets the container without it.
const EnvOomScoreAdj = "APP_DATABASE_OOM_SCORE_ADJ"

// Above the control plane (-900) and protected apps (-500), below ordinary containers (0).
const defaultOomScoreAdj = -400

// One above the control plane, so a database is never killed after it.
const minOomScoreAdj = -899

var oomRejectedLog, oomRefusedLog sync.Once

// WithOomScoreAdj supplies the live setting, which the environment variable only seeds.
func WithOomScoreAdj(fn func() int) Option {
	return func(c *Controller) { c.oomScore = fn }
}

func (c *Controller) oomScoreAdj() int {
	if c.oomScore == nil {
		return oomScoreAdj()
	}
	// An environment seed is not range checked by the settings service.
	return boundedOomScore(c.oomScore())
}

func boundedOomScore(n int) int {
	if n < minOomScoreAdj || n > 0 {
		oomRejectedLog.Do(func() { warnOomScoreRejected(strconv.Itoa(n)) })
		return defaultOomScoreAdj
	}
	return n
}

func warnOomScoreRejected(raw string) {
	slog.Warn("database: OOM score rejected, using the default", slog.String("env", EnvOomScoreAdj), slog.String("value", raw), slog.Int("min", minOomScoreAdj), slog.Int("max", 0), slog.Int("default", defaultOomScoreAdj))
}

func oomScoreAdj() int {
	// ref: 64e6388207a5
	raw := strings.TrimSpace(os.Getenv(EnvOomScoreAdj))
	if raw == "" {
		return defaultOomScoreAdj
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		oomRejectedLog.Do(func() { warnOomScoreRejected(raw) })
		return defaultOomScoreAdj
	}
	return boundedOomScore(n)
}

// oomScoreRefused reports a runtime that may not lower the score, such as an unprivileged LXC.
func oomScoreRefused(spec docker.ContainerSpec, err error) bool {
	if err == nil || spec.OomScoreAdj >= 0 {
		return false
	}
	msg := strings.ToLower(err.Error())
	return (strings.Contains(msg, "oom_score_adj") || strings.Contains(msg, "oom score")) &&
		(strings.Contains(msg, "permission denied") || strings.Contains(msg, "operation not permitted"))
}
