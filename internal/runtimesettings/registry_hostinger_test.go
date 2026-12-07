package runtimesettings

import "testing"

func TestHostingerBaseURLOnlyPublicAddressByDefault(t *testing.T) {
	if err := hostingerBaseURLCheck(DefaultHostingerAPIBaseURL + "/"); err != nil {
		t.Fatalf("public address refused: %v", err)
	}
	for _, v := range []string{"https://evil.example.test", "http://developers.hostinger.com", "https://developers.hostinger.com@evil.example.test"} {
		if err := hostingerBaseURLCheck(v); err == nil {
			t.Errorf("%q must be refused without the dev switch", v)
		}
	}
}
