//go:build windows

package core

import (
	"context"
	"log/slog"
)

// Supervisor is a stub: an external engine needs unix sockets, so built-in deciders stay in use.
type Supervisor struct {
	cfg    Config
	logger *slog.Logger
}

// NewSupervisor prepares the stub supervisor.
func NewSupervisor(cfg Config, _ string, logger *slog.Logger) *Supervisor {
	// ref: 6280212a973c
	return &Supervisor{cfg: cfg, logger: logger}
}

// Status reports that an external engine is not supported here.
func (s *Supervisor) Status() Status {
	if s.cfg.Mode == ModeOff || s.cfg.Path == "" {
		return Status{State: StateDisabled}
	}
	return Status{State: StateUnsupported}
}

// Run does nothing beyond a log line when an engine path was configured.
func (s *Supervisor) Run(context.Context) {
	if s.cfg.Mode != ModeOff && s.cfg.Path != "" {
		s.logger.Warn("external decision engine is not supported on this platform; using built-in deciders")
	}
}
