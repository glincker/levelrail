package api

import (
	"encoding/json"
	"testing"
)

func TestDeviceClassFromUserAgent(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1":                        DeviceClassTablet,
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1": DeviceClassMobile,
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36":          DeviceClassMobile,
		"Mozilla/5.0 (Linux; Android 14; SM-X900) AppleWebKit/537.36 Chrome/120.0 Safari/537.36":                 DeviceClassTablet,
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Chrome/120.0 Safari/605.1.15":      DeviceClassDesktop,
		"levelrail-cli/v1.7.4": DeviceClassCLI,
		"curl/8.4.0":           DeviceClassAPI,
	}
	for ua, want := range cases {
		if got := deviceClassFromUserAgent(ua); got != want {
			t.Errorf("%q: got %q want %q", ua, got, want)
		}
	}
}

func TestSessionResourceDeviceClassField(t *testing.T) {
	raw, err := json.Marshal(sessionResource{ID: "s1", DeviceClass: DeviceClassMobile})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m["device_class"] != "mobile" {
		t.Fatalf("device_class missing: %s", raw)
	}
	raw, _ = json.Marshal(sessionResource{ID: "s2"})
	var empty map[string]any
	if err := json.Unmarshal(raw, &empty); err != nil {
		t.Fatal(err)
	}
	if _, ok := empty["device_class"]; ok {
		t.Fatalf("empty class must be omitted: %s", raw)
	}
}
