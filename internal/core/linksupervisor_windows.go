//go:build windows

package core

import (
	"context"
	"log/slog"

	api "github.com/glincker/levelrail/coreapi"
)

// LinkSupervisor is a stub: the link role needs unix sockets, so linking is unavailable here.
type LinkSupervisor struct{}

// NewLinkSupervisor prepares the stub.
func NewLinkSupervisor(LinkConfig, string, *slog.Logger) *LinkSupervisor { return &LinkSupervisor{} }

// Status reports that linking is not supported on this platform.
func (s *LinkSupervisor) Status() LinkRoleStatus {
	// ref: ae9e981daa8f
	return LinkRoleStatus{State: StateUnsupported, MinVersion: MinLinkEngineVersion}
}

// Core always fails closed.
func (s *LinkSupervisor) Core() (api.LinkCore, error) {
	return nil, errLinkUnavailable(StateUnsupported)
}

// SetEnabled does nothing here.
func (s *LinkSupervisor) SetEnabled(bool) {}

// SetNeeded does nothing here.
func (s *LinkSupervisor) SetNeeded(bool) {}

// SetBackend does nothing here.
func (s *LinkSupervisor) SetBackend(LinkBackend) {}

// Run returns at once.
func (s *LinkSupervisor) Run(context.Context, string) {}
