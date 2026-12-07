package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"testing"
	"time"
)

func TestRenewRefusedForSpentBudgetOnNewIntermediate(t *testing.T) {
	rt, db, cookie := certFlowRouter(t, caaDNS{})
	const domain = "shop.example.dev"
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: domain}, DNSNames: []string{domain},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(80 * 24 * time.Hour),
	}
	parent := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "YE1", Organization: []string{"Let's Encrypt"}}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	key := "certificates/acme/" + domain + "/" + domain + ".crt"
	if err := db.SaveCertStorageValue(context.Background(), key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		t.Fatal(err)
	}
	// Four earlier issuances plus the stored one reach the weekly limit of five.
	for i := range 4 {
		rt.certLedger.RecordIssued(domain, now.Add(-time.Duration(i+2)*time.Hour), now)
	}
	if code := certFlowDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/domains/"+domain+"/cert/renew", nil, nil); code != http.StatusTooManyRequests {
		t.Fatalf("renew = %d, want 429", code)
	}
}
