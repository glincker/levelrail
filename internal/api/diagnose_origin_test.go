package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/store"
)

func TestOriginFactNeedsATrustedCertificate(t *testing.T) {
	rt, _ := newTestRouter(t)
	svc := &store.DesiredService{Name: "web", Domains: []string{"*.example.com", "unverified.example.com"}}
	var f diagnose.Facts
	rt.addOriginFacts(context.Background(), svc, &f)
	if f.VerifiedOrigin != "" {
		t.Errorf("got %q for a domain with no certificate", f.VerifiedOrigin)
	}
}

func TestProvesOriginNeedsAKnownSigner(t *testing.T) {
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	later, past := now.Add(time.Hour), now.Add(-time.Hour)
	live := func(k certflow.Kind) domainCertStatusResource {
		return domainCertStatusResource{State: certFlowIssued, Kind: k, NotAfter: &later}
	}
	expired, unknown, staging := live(certflow.KindLetsEncrypt), live(certflow.KindLetsEncrypt), live(certflow.KindLetsEncrypt)
	expired.NotAfter, unknown.NotAfter, staging.Staging = &past, nil, true
	tests := []struct {
		name string
		st   domainCertStatusResource
		want bool
	}{
		{"public CA", live(certflow.KindLetsEncrypt), true},
		{"custom, maybe self-signed", live(certflow.KindCustom), false},
		{"unrecognized issuer", live(certflow.KindOther), false},
		{"internal CA", live(certflow.KindInternal), false},
		{"staging", staging, false},
		{"expired", expired, false},
		{"unknown expiry", unknown, false},
	}
	for _, tc := range tests {
		if got := provesOrigin(tc.st, now); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
