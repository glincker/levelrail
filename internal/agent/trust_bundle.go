package agent

import (
	"bytes"
	"context"
	"crypto/x509"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/kit/netguard"
)

// agentTrust is separate from netguard.DefaultTrust so an in-process agent never clears the server's pool.
// It feeds outbound HTTPS only; the mTLS link to the control plane keeps its enrollment CA.
var agentTrust = netguard.NewTrustStore()

// TrustRoots is the merged pool for agent outbound HTTPS, or nil for the system roots.
func TrustRoots() *x509.CertPool { return agentTrust.Roots() }

// TrustBundleSource returns the root CA PEM agents should trust, or nil for none.
type TrustBundleSource func(ctx context.Context) []byte

// SetTrustBundleSource wires the bundle provider; safe to call after the server starts.
func (s *Server) SetTrustBundleSource(src TrustBundleSource) {
	// ref: 730af2a7b091
	s.trustSrc.Store(&src)
}

func (s *Server) trustBundle(ctx context.Context) []byte {
	if p := s.trustSrc.Load(); p != nil && *p != nil {
		return (*p)(ctx)
	}
	return nil
}

// trustLoop sends the bundle on session start and again whenever it changes, until done closes.
func (s *Server) trustLoop(ctx context.Context, nodeID string, m *mux, every time.Duration, done <-chan struct{}) {
	if every <= 0 {
		every = defaultSilencePushEvery
	}
	var last []byte
	sent := false
	push := func() {
		cur := bytes.TrimSpace(s.trustBundle(ctx))
		// The first frame always goes out, so a reconnecting agent drops roots that were removed while it was away.
		if sent && bytes.Equal(cur, last) {
			return
		}
		frame := &agentpb.ControlMessage{Payload: &agentpb.ControlMessage_TrustBundle{TrustBundle: &agentpb.TrustBundle{Pem: cur}}}
		if err := m.sendFrame(frame); err != nil {
			s.logger.Warn("agent: session: trust bundle push failed", slog.String("node_id", nodeID), slog.String("error", err.Error()))
			return
		}
		last, sent = bytes.Clone(cur), true
	}
	push()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-t.C:
			push()
		}
	}
}

// applyTrustBundle swaps the agent's outbound pool; a bad bundle keeps the previous one.
func applyTrustBundle(logger *slog.Logger, pem []byte) {
	gen, err := agentTrust.Set(pem)
	if err != nil {
		logger.Warn("agent: trust bundle rejected, previous roots kept", slog.String("error", err.Error()))
		return
	}
	logger.Info("agent: trust bundle applied", slog.Int("anchors", agentTrust.Count()), slog.Uint64("generation", gen))
}
