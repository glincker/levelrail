package agent

import (
	"context"
	"net"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
)

// WithSessionObserver calls f with each authenticated node's remote IP as
// its session opens, so the mesh can record where to reach that node.
func WithSessionObserver(f func(nodeID, remoteIP string)) Option {
	return func(s *Server) { s.onSession = f }
}

func (s *Server) observeSession(ctx context.Context, nodeID string) {
	if s.onSession == nil {
		return
	}
	if ip := peerIP(ctx); ip != "" {
		s.onSession(nodeID, ip)
	}
}

func peerIP(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok || p.Addr == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(p.Addr.String())
	if err != nil {
		return ""
	}
	return host
}

// SessionDial is what an open agent session shows about the address the agent dialed.
type SessionDial struct {
	// ServerName is the name the agent asked for in the handshake, empty for an IP address.
	ServerName string
	// LocalIP is the address of this end of the connection.
	LocalIP string
	// RemoteIP is the address the agent connects from.
	RemoteIP string
}

// SessionDials says for every connected node which address its live session was opened to.
// It is read from the open sessions, so it is empty after a restart until nodes reconnect.
func (s *Server) SessionDials() map[string]SessionDial {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	out := make(map[string]SessionDial, len(s.sessions))
	for nodeID, live := range s.sessions {
		if live.m == nil {
			continue
		}
		stream, ok := live.m.stream.(interface{ Context() context.Context })
		if !ok {
			continue
		}
		out[nodeID] = dialOf(stream.Context())
	}
	return out
}

func dialOf(ctx context.Context) SessionDial {
	var d SessionDial
	p, ok := peer.FromContext(ctx)
	if !ok {
		return d
	}
	d.RemoteIP = peerIP(ctx)
	if info, ok := p.AuthInfo.(credentials.TLSInfo); ok {
		d.ServerName = info.State.ServerName
	}
	if p.LocalAddr != nil {
		if host, _, err := net.SplitHostPort(p.LocalAddr.String()); err == nil {
			d.LocalIP = host
		}
	}
	return d
}
