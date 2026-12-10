package agent

import (
	"crypto/x509"
	"testing"
	"time"
)

func TestLiveServerCertReissuesWhenHostsChange(t *testing.T) {
	ca, err := GenerateCA()
	if err != nil {
		t.Fatal(err)
	}
	hosts := []string{"127.0.0.1"}
	l := &liveServerCert{ca: ca, validFor: time.Hour, hosts: func() []string { return hosts }}
	sans := func() *x509.Certificate {
		leaf, err := x509.ParseCertificate(l.current().Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		return leaf
	}
	first := sans()
	if again := sans(); !again.Equal(first) {
		t.Fatal("unchanged hosts must not reissue")
	}
	hosts = []string{"127.0.0.1", "agents.example.com"}
	next := sans()
	if next.VerifyHostname("agents.example.com") != nil || next.VerifyHostname("127.0.0.1") != nil {
		t.Fatalf("new certificate misses a host: %v %v", next.DNSNames, next.IPAddresses)
	}
}
