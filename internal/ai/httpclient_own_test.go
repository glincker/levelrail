package ai

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestHTTPClient_RefusesThisServer(t *testing.T) {
	t.Setenv("APP_PUBLIC_HOST", "203.0.112.7")
	t.Setenv(netguard.AllowServerAddressEnv, "")
	resp, err := NewHTTPClient(false).Get("http://203.0.112.7:5432/")
	if err == nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, errBlockedAddress) {
		t.Fatalf("err = %v, want errBlockedAddress", err)
	}
}
