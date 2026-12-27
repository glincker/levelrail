package main

import (
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/ddns"
)

// startDDNS runs the dynamic DNS updater from the stored setting; env only seeds the defaults.
func (s *bootState) startDDNS() {
	hooks := ddns.Hooks{
		OnAlert: func(msg string) {
			s.logger.Error("ddns alert", slog.String("message", msg))
			s.apiRouter.NotifyDDNS(s.ctx, true, msg)
		},
		// Also fires on the first write after a start, so only an open alert counts as a recovery.
		OnRecover: func() {
			if s.apiRouter.NotifyDDNS(s.ctx, false, "") {
				s.logger.Info("ddns recovered")
			}
		},
	}
	var sec ddns.Secrets
	if s.secretsManager != nil {
		sec = s.secretsManager
	}
	m := ddns.NewManager(s.ctx, sec, os.Getenv, s.logger, hooks)
	s.apiRouter.SetDDNS(m)
	if err := m.Reconcile(s.ctx); err != nil {
		s.logger.Warn("ddns not started", slog.String("error", err.Error()))
	}
}
