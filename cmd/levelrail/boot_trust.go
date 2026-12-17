package main

import "log/slog"

// startTrustAnchors applies the stored root CAs before the first fetch and lets agents receive them.
func (s *bootState) startTrustAnchors() {
	// ref: f97ea4cf8693
	if err := s.apiRouter.LoadTrustAnchors(s.ctx); err != nil {
		s.logger.Warn("trust anchors not applied, system roots stay in use", slog.String("error", err.Error()))
	}
	if s.agentServer != nil {
		s.agentServer.SetTrustBundleSource(s.apiRouter.AgentTrustBundle)
	}
}
