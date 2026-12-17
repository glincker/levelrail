package eventhook

import (
	"slices"
	"testing"
)

func TestCertRenewedEventTypeAccepted(t *testing.T) {
	if !slices.Contains(EventTypes(), "cert.renewed") {
		t.Fatal("cert.renewed is not offered as an event type")
	}
	if !Matches([]string{"cert.renewed"}, "cert.renewed") {
		t.Fatal("a cert.renewed subscription does not match")
	}
}
