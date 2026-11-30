package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent/pinned"
)

// fakeAgentCA serves a leaf signed by a fresh CA and returns the listener address and the CA fingerprint.
func fakeAgentCA(t *testing.T) (addr, caFingerprint string) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test agent ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "control plane"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{"h2"},
		Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER, caDER}, PrivateKey: leafKey}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func() {
				_ = c.(*tls.Conn).Handshake()
				_ = c.Close()
			}()
		}
	}()
	return ln.Addr().String(), pinned.Fingerprint(caDER)
}

func nodeEnv(string) (string, bool) { return "", false }

func TestDoctorNode_PinMismatch(t *testing.T) {
	addr, goodPin := fakeAgentCA(t)
	wrongPin := strings.Repeat("ab", 32)
	in := doctorNodeInput{Prog: "lrail", Addr: addr, CAPin: wrongPin, PinSource: "--ca-fingerprint"}

	rep := runDoctorNodeChecks(context.Background(), in, nodeEnv)
	if rep.OK {
		t.Fatal("a pin mismatch must fail the report")
	}
	port, pin := rep.Checks[0], rep.Checks[1]
	if port.Status != doctorOK {
		t.Fatalf("agent port: %+v", port)
	}
	if pin.ID != "agent_pin" || pin.Status != doctorFail || !strings.Contains(pin.Message, "does not match the pin") {
		t.Fatalf("agent pin must fail on a mismatch: %+v", pin)
	}
	// Only the short pinned id may be printed, never the full pin or anything to override it.
	out := pin.Message + pin.Why + strings.Join(pin.Next, " ")
	if strings.Contains(out, wrongPin) || strings.Contains(out, goodPin) {
		t.Fatalf("full fingerprint leaked into the output: %s", out)
	}
	if strings.Contains(out, "--insecure") || strings.Contains(out, "--force") {
		t.Fatalf("a mismatch must not suggest an override: %s", out)
	}

	in.CAPin = goodPin
	ok := runDoctorNodeChecks(context.Background(), in, nodeEnv)
	if !ok.OK || ok.Checks[1].Status != doctorOK {
		t.Fatalf("the right pin must pass: %+v", ok.Checks)
	}

	in.CAPin = ""
	none := runDoctorNodeChecks(context.Background(), in, nodeEnv)
	if none.Checks[1].Status != doctorWarn || !none.OK {
		t.Fatalf("no pin is a warning, never a pass: %+v", none.Checks[1])
	}
}

func TestDoctorNode_PortClosed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	rep := runDoctorNodeChecks(context.Background(), doctorNodeInput{Prog: "lrail", Addr: addr, CAPin: strings.Repeat("cd", 32)}, nodeEnv)
	if rep.OK || rep.Checks[0].Status != doctorFail || rep.Checks[1].Status != doctorSkipped {
		t.Fatalf("closed port must fail and skip the pin check: %+v", rep.Checks)
	}
}

func TestDoctorNode_PinNormalizing(t *testing.T) {
	for in, want := range map[string]string{
		"sha256:AB:CD": "abcd",
		"SHA256:abcd":  "abcd",
		"abcd":         "abcd",
	} {
		if got := normalizeNodePin(in); got != want {
			t.Errorf("normalizeNodePin(%q) = %q, want %q", in, got, want)
		}
	}
}
