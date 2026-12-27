package api

import (
	"errors"
	"testing"
)

func TestClassifySAMLFailure(t *testing.T) {
	tests := []struct{ reason, want string }{
		{"audience is not this service provider", samlFailAudience},
		{"Signature could not be verified", samlFailSignature},
		{"assertion not signed", samlFailSignature},
		{"expired at 2026-01-01", samlFailClockSkew},
		{"InResponseTo does not match", samlFailRequest},
		{"malformed xml", samlFailUnreadable},
	}
	for _, tc := range tests {
		if got := classifySAMLFailure(errors.New(tc.reason)); got != tc.want {
			t.Errorf("%q = %s, want %s", tc.reason, got, tc.want)
		}
	}
}
