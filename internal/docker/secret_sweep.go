package docker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	dockerclient "github.com/moby/moby/client"
)

// Env names that tune the sweep of secret directories no container owns.
const (
	EnvSecretSweepSeconds    = "APP_SECRET_SWEEP_SECONDS"         //nolint:gosec // env var name, not a credential
	EnvSecretSweepAgeSeconds = "APP_SECRET_SWEEP_MIN_AGE_SECONDS" //nolint:gosec // env var name, not a credential
)

// Only names writeSecretFiles makes, so nothing else in a shared root is touched.
var stagedDirName = regexp.MustCompile(`^[^/~]+` + secretDirSep + `[0-9a-f]{16}$`)

func secondsEnv(getenv func(string) string, key string, def time.Duration) time.Duration {
	// ref: 1758e8417100
	n, err := strconv.Atoi(getenv(key))
	if err != nil || n <= 0 {
		return def
	}
	return time.Duration(n) * time.Second
}

// SecretSweepFromEnv returns how often to sweep and how old a directory must be.
// The age covers the gap between staging files and creating their container.
func SecretSweepFromEnv(getenv func(string) string) (every, minAge time.Duration) {
	return secondsEnv(getenv, EnvSecretSweepSeconds, time.Hour), secondsEnv(getenv, EnvSecretSweepAgeSeconds, 15*time.Minute)
}

// SweepSecretDirs deletes secret directories no container refers to. Every
// container on the daemon counts, and a failed listing keeps everything.
func (c *Client) SweepSecretDirs(ctx context.Context, minAge time.Duration) error {
	root := SecretFilesDir()
	// Read first: a directory staged after the listing is then never a candidate.
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("docker: read secret directories: %w", err)
	}
	all, err := c.containerList(ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return fmt.Errorf("docker: list containers before sweeping secret directories: %w", err)
	}
	used := make(map[string]bool, len(all))
	for _, cs := range all {
		used[cs.Labels[secretDirLabel]] = true
	}
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if !e.IsDir() || !stagedDirName.MatchString(e.Name()) || used[dir] {
			continue
		}
		if info, err := e.Info(); err != nil || time.Since(info.ModTime()) < minAge {
			continue
		}
		dropSecretDir(dir)
	}
	return nil
}
