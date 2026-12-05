package api

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestEncryptionAccessFromRequest(t *testing.T) {
	tests := []struct {
		name, remote, proto string
		tls                 bool
		want                encryptionState
	}{
		{"direct tls", "203.0.113.5:1", "", true, encryptionOn},
		{"plain", "203.0.113.5:1", "", false, encryptionOff},
		{"untrusted forwarded header", "203.0.113.5:1", "https", false, encryptionOff},
		{"loopback proxy", "127.0.0.1:1", "https", false, encryptionOn},
	}
	for _, tt := range tests {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tt.remote
		if tt.proto != "" {
			r.Header.Set("X-Forwarded-Proto", tt.proto)
		}
		if tt.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if got := encryptionAccess(r).State; got != tt.want {
			t.Errorf("%s: state = %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestEncryptionAgentsAndMeshNeverOverclaim(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Hour)
	rt := &Router{localNodeID: "local"}
	nodes := []store.Node{
		{ID: "local", Status: store.NodeStatusOnline},
		{ID: "up", Status: store.NodeStatusOnline},
		{ID: "down", Status: store.NodeStatusOffline},
		{ID: "old", Status: store.NodeStatusOnline, CertNotAfter: &past},
	}
	want := map[string]encryptionState{"up": encryptionOn, "down": encryptionUnknown, "old": encryptionUnknown}
	rows := rt.encryptionAgents(nodes, now)
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for _, r := range rows {
		if r.State != want[r.ID] {
			t.Errorf("%s: state = %s, want %s", r.ID, r.State, want[r.ID])
		}
	}
	for _, r := range rt.encryptionMesh(t.Context(), nodes, now) {
		if r.State != encryptionOff {
			t.Errorf("mesh off %s: state = %s", r.ID, r.State)
		}
	}
}

func TestEncryptionBackupTransportAndBounds(t *testing.T) {
	for endpoint, secure := range map[string]bool{
		"https://s3.example.com": true, "http://s3.example.com": false, "sftp+host:22": true,
		"dav+http://x": false, "dav+https://x": true, "s3.example.com": false,
	} {
		if got, _ := backupTransport(store.BackupTarget{Endpoint: endpoint}); got != secure {
			t.Errorf("%s: secure = %v, want %v", endpoint, got, secure)
		}
	}
	s := encSection("x", make([]encryptionRow, encryptionMaxRows+5))
	if len(s.Rows) != encryptionMaxRows || s.Total != encryptionMaxRows+5 {
		t.Errorf("rows = %d total = %d", len(s.Rows), s.Total)
	}
}

func TestEncryptionDemoDenied(t *testing.T) {
	if !demoReadDenied("/api/v1/security/encryption") {
		t.Fatal("encryption view must be closed to demo visitors")
	}
}

func TestEncryptionAgentRefused(t *testing.T) {
	s := store.AIControlSettings{Mode: store.AIControlModeAdmin}
	req := agentRequest{Ability: AbilityRoot, Method: http.MethodGet, Path: "/api/v1/security/encryption", Pattern: "GET /api/v1/security/encryption"}
	if ok, _, err := evaluateAgentAccess(s, true, req, nil); err != nil || ok {
		t.Fatalf("agent read allowed = %v, err = %v", ok, err)
	}
}
