package runtimesettings

import "testing"

func TestInternalSuffixCheck(t *testing.T) {
	for item, ok := range map[string]bool{
		"com": false, "net": false, "co.uk": false, "*.com": false,
		"corp": true, "lan": true, "intra.example.net": true,
	} {
		if err := internalSuffixCheck(item); (err == nil) != ok {
			t.Errorf("internalSuffixCheck(%q) = %v, want ok=%v", item, err, ok)
		}
	}
}
