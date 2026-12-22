package api

import "testing"

func TestNormalizeNetworkDeviceBlocksUnsafeTargets(t *testing.T) {
	for _, tc := range []struct {
		address, adminURL string
		ok                bool
	}{
		{"192.168.1.1", "https://192.168.1.1/admin", true},
		{"router.lan:8080", "", true},
		{"[fd12::1]:443", "", true},
		{"127.0.0.1", "", false},
		{"[::1]:80", "", false},
		{"::ffff:127.0.0.1", "", false},
		{"169.254.169.254", "", false},
		{"fe80::1", "", false},
		{"0.0.0.0", "", false},
		{"localhost:80", "", false},
		{"metadata.google.internal", "", false},
		{"192.168.1.1", "http://169.254.169.254/latest", false},
		{"192.168.1.1", "file:///etc/passwd", false},
		{"192.168.1.1", "http://user:pw@192.168.1.1", false},
		{"192.168.1.1:99999", "", false},
	} {
		_, err := normalizeNetworkDevice(networkDeviceRequest{Name: "n", Kind: "router", Address: tc.address, AdminURL: tc.adminURL})
		if (err == nil) != tc.ok {
			t.Errorf("address %q url %q: err = %v, want ok %v", tc.address, tc.adminURL, err, tc.ok)
		}
	}
}
