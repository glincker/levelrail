package application

import (
	"context"
	"log/slog"
	"maps"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// Names an app can read to learn what it is running. The prefix is reserved for the platform.
const (
	SystemEnvGitCommit   = "LEVELRAIL_GIT_COMMIT"
	SystemEnvGitBranch   = "LEVELRAIL_GIT_BRANCH"
	SystemEnvDeployID    = "LEVELRAIL_DEPLOY_ID"
	SystemEnvAppURL      = "LEVELRAIL_APP_URL"
	SystemEnvEnvironment = "LEVELRAIL_ENVIRONMENT"
)

// SystemEnvStore reads the facts behind the system variables. *store.DB satisfies it.
type SystemEnvStore interface {
	GetReleaseInfo(ctx context.Context, serviceName, image string) (store.ReleaseInfo, error)
	GetEnvironment(ctx context.Context, id string) (store.Environment, error)
}

// SystemEnvSource supplies the system variables of a new container.
type SystemEnvSource struct {
	Store SystemEnvStore
	// Enabled is read for each container; nil means on.
	Enabled func(ctx context.Context) bool
	// AppURL returns the app's public address, "" when it has none. nil leaves it out.
	AppURL func(ctx context.Context, service string) string
}

// WithSystemEnv gives every new container the LEVELRAIL_* variables.
func WithSystemEnv(src SystemEnvSource) Option {
	// ref: 96c5cb6b2704
	return func(ctrl *Controller) { ctrl.systemEnv = src }
}

// A manual build can carry a branch or tag name where a commit belongs.
var gitCommitLike = lazyre.New(`^[0-9a-f]{7,64}$`)

// withSystemEnv returns env plus the system variables it does not already set.
// Call it only on the env handed to Docker, never before a fingerprint: these values
// change with a domain or a rollback, and must not make a running container look stale.
func (c *Controller) withSystemEnv(ctx context.Context, desired *store.DesiredService, releaseImage string, env map[string]string) map[string]string {
	src := c.systemEnv
	if src.Store == nil || (src.Enabled != nil && !src.Enabled(ctx)) {
		return env
	}
	// A failed read leaves the variable unset: it must never hold up a deploy.
	warn := func(what string, err error) {
		slog.Warn("application: system variable left unset", slog.String("service", c.serviceName), slog.String("source", what), slog.String("error", err.Error()))
	}
	out := make(map[string]string, len(env)+5)
	if info, err := src.Store.GetReleaseInfo(ctx, c.serviceName, releaseImage); err != nil {
		warn("release", err)
	} else {
		out[SystemEnvDeployID] = info.DeployID
		if gitCommitLike.MatchString(info.Commit) {
			out[SystemEnvGitCommit] = info.Commit
		}
		out[SystemEnvGitBranch] = info.Branch
	}
	if desired.EnvironmentID != "" {
		if e, err := src.Store.GetEnvironment(ctx, desired.EnvironmentID); err != nil {
			warn("environment", err)
		} else {
			out[SystemEnvEnvironment] = e.Name
		}
	}
	if src.AppURL != nil {
		out[SystemEnvAppURL] = src.AppURL(ctx, c.serviceName)
	}
	maps.DeleteFunc(out, func(_, v string) bool { return v == "" })
	maps.Copy(out, env)
	return out
}
