package agent

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"log/slog"
	"math/big"
	"sync"
	"testing"
	"time"
)

func trustTestPEM(t *testing.T, isCA bool) []byte {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Agent Test Root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: isCA, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestTrustBundleApplyIsRaceSafe(t *testing.T) {
	t.Cleanup(func() { _, _ = agentTrust.Set(nil) })
	ca := trustTestPEM(t, true)
	logger := slog.New(slog.DiscardHandler)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if i%2 == 0 {
					applyTrustBundle(logger, ca)
				} else {
					_ = TrustRoots()
				}
			}
		}(i)
	}
	wg.Wait()
	if agentTrust.Count() != 1 || TrustRoots() == nil {
		t.Fatal("the pushed CA must be in effect")
	}
	applyTrustBundle(logger, nil)
	if TrustRoots() != nil {
		t.Fatal("an empty bundle must restore the system roots")
	}
}

func TestTrustBundleRejectsNonCAAndKeepsPrevious(t *testing.T) {
	t.Cleanup(func() { _, _ = agentTrust.Set(nil) })
	logger := slog.New(slog.DiscardHandler)
	applyTrustBundle(logger, trustTestPEM(t, true))
	gen := agentTrust.Generation()
	applyTrustBundle(logger, trustTestPEM(t, false))
	if agentTrust.Generation() != gen || agentTrust.Count() != 1 {
		t.Fatal("a non CA bundle must be refused and the previous pool kept")
	}
}
