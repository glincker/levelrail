package main

import (
	"crypto/x509"
	"encoding/pem"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/store"
)

func TestAgentCertKeepsTheOldAddressAfterARestart(t *testing.T) {
	const old, next = "203.0.113.10", "cp.example.com"
	t.Setenv("APP_AGENT_ADVERTISE_HOST", old)
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ca, err := agent.GenerateCA()
	if err != nil {
		t.Fatal(err)
	}

	_ = agentCertHosts(advertiseHostFromStore(ctx, db), db)
	if err := agentaddr.Change(ctx, db, agentAdvertiseHost(), next, "root", time.Now()); err != nil {
		t.Fatal(err)
	}

	boot := advertiseHostFromStore(ctx, db)
	if boot != next {
		t.Fatalf("address after the restart = %q", boot)
	}
	certPEM, _, err := ca.IssueServerCert(agentCertHosts(boot, db)(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{old, next} {
		if err := leaf.VerifyHostname(host); err != nil {
			t.Errorf("an agent that dials %s is refused: %v", host, err)
		}
	}
}
