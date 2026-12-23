package api

import "testing"

func TestTunnelCheckHostname(t *testing.T) {
	for in, ok := range map[string]bool{
		"nas.example.com": true, "NAS.Example.com.": true,
		"127.0.0.1": false, "192.168.1.1": false, "0x7f.1": false, "localhost": false, "[::1]": false,
		"nas.local": false, "svc.internal": false, "example.com:8080": false, "example.com/x": false, "u@example.com": false,
	} {
		if _, got := tunnelCheckHostname(in); got != ok {
			t.Errorf("tunnelCheckHostname(%q) = %v, want %v", in, got, ok)
		}
	}
}

func TestPublicDialOnly(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:443", "10.0.0.1:443", "169.254.169.254:443", "[::1]:443"} {
		if publicDialOnly("tcp", addr, nil) == nil {
			t.Errorf("%s must be refused", addr)
		}
	}
}

func TestClassifyTunnelResponse(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{200, "", tunnelCheckOK}, {302, "", tunnelCheckOK}, {502, "", tunnelCheckOriginUnreachable},
		{530, "error code: 1033", tunnelCheckConnectorDown}, {404, "", tunnelCheckNoRoute},
	} {
		if got := classifyTunnelResponse(c.status, true, c.body); got != c.want {
			t.Errorf("status %d = %q, want %q", c.status, got, c.want)
		}
	}
}

func TestDashboardTunnelPasskeyResetNeedsItsOwnConfirm(t *testing.T) {
	needs := []string{confirmPasskeys}
	if !dashboardTunnelUnconfirmed(dashboardTunnelRequest{Overwrite: true, ReplaceConnector: true}, needs) {
		t.Fatal("overwrite must not accept a passkey reset")
	}
	if dashboardTunnelUnconfirmed(dashboardTunnelRequest{AcceptPasskeyReset: true}, needs) {
		t.Fatal("accept_passkey_reset must accept it")
	}
}
