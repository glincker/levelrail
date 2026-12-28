package api

import (
	"context"
	"crypto/x509"
	"errors"
	"testing"
)

func TestConnectCertificate(t *testing.T) {
	leaf := &x509.Certificate{Raw: []byte("leaf")}
	tests := []struct {
		name, url, want string
		dialErr         error
	}{
		{name: "plain http", url: "http://panel.example.com", want: connectCertPlainHTTP},
		{name: "unreachable", url: "https://panel.example.com", want: connectCertUnverified, dialErr: errors.New("refused")},
		{name: "not publicly trusted", url: "https://panel.example.com", want: connectCertInternal},
		{name: "no host", url: "https://", want: connectCertUnverified},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := &Router{}
			rt.tlsServed().dial = func(context.Context, string, string) ([]*x509.Certificate, error) {
				if tc.dialErr != nil {
					return nil, tc.dialErr
				}
				return []*x509.Certificate{leaf}, nil
			}
			t.Cleanup(func() { tlsServedStates.Delete(rt) })
			got := rt.connectCertificate(context.Background(), tc.url)
			if got.State != tc.want {
				t.Fatalf("state = %q, want %q", got.State, tc.want)
			}
			if tc.want == connectCertInternal && got.Fingerprint != certFingerprint(leaf) {
				t.Fatalf("fingerprint = %q", got.Fingerprint)
			}
		})
	}
}
