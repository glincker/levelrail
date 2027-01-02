package agent

import (
	"context"
	"crypto/tls"
	"net"
	"testing"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
)

type dialedStream struct {
	*fakeSessionStream
	ctx context.Context
}

func (d dialedStream) Context() context.Context { return d.ctx }

func TestSessionDialsReadsTheOpenSession(t *testing.T) {
	ctx := peer.NewContext(t.Context(), &peer.Peer{
		Addr:      &net.TCPAddr{IP: net.ParseIP("198.51.100.7"), Port: 50000},
		LocalAddr: &net.TCPAddr{IP: net.ParseIP("203.0.113.10"), Port: 9443},
		AuthInfo:  credentials.TLSInfo{State: tls.ConnectionState{ServerName: "cp.example.com"}},
	})
	s := &Server{sessions: map[string]*liveSession{
		"node_a": {m: &mux{stream: dialedStream{ctx: ctx}}},
		"node_b": {},
	}}
	got := s.SessionDials()
	want := SessionDial{ServerName: "cp.example.com", LocalIP: "203.0.113.10", RemoteIP: "198.51.100.7"}
	if len(got) != 1 || got["node_a"] != want {
		t.Fatalf("dials = %+v", got)
	}
}
