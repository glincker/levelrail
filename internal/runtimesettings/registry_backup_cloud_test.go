package runtimesettings

import "testing"

func TestCloudTokenCheckIntervalAllowsZeroOrAtLeastAnHour(t *testing.T) {
	var check func(string) error
	for _, d := range Definitions() {
		if d.Key == KeyBackupCloudTokenCheckInterval {
			check = d.CheckValue
		}
	}
	if check == nil {
		t.Fatal("setting has no value check")
	}
	for value, valid := range map[string]bool{"0s": true, "1h0m0s": true, "24h0m0s": true, "1s": false, "59m0s": false, "721h0m0s": false} {
		if err := check(value); (err == nil) != valid {
			t.Errorf("check(%q) = %v, want valid %v", value, err, valid)
		}
	}
}
