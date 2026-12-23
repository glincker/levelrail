//go:build !windows

package core

import "context"

// RunUncaged starts the link role as the test's own user, for tests about anything but isolation.
func (s *LinkSupervisor) RunUncaged() {
	s.launch = func(ctx context.Context, cfg LinkConfig, dir string, data []byte, env ...string) (*engineProc, error) {
		return launchEngine(ctx, cfg.Engine, dir, data, env...)
	}
}
