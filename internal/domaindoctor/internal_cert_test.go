package domaindoctor

import (
	"context"
	"testing"
	"time"
)

func TestShortLivedInternalCertDoesNotWarn(t *testing.T) {
	now := time.Now()
	rn := &run{
		facts: Facts{Domain: "shop.example.com", Cert: &CertFacts{Issuer: "Caddy Local Authority - ECC Intermediate", NotAfter: now.Add(11 * time.Hour), Status: certStatusExpiringSoon}},
		opts:  Options{Now: func() time.Time { return now }, ExpiryWarnDays: 30},
	}
	if c := rn.checkStoredCert(context.Background()); c.State != StatePass {
		t.Errorf("state = %s %q %q, want pass", c.State, c.Title, c.Detail)
	}
}
