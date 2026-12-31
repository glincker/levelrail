package compose

import "testing"

func TestVolumeShortForm_ModeList(t *testing.T) {
	for raw, want := range map[string]bool{
		"data:/d:ro": true, "data:/d:ro,z": true, "/h:/c:z,ro": true,
		"data:/d": false, "data:/d:rw": false, "data:/d:rw,z": false, "data:/d:z": false,
	} {
		var v Volume
		if err := v.parseVolumeShortForm(raw); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if v.ReadOnly != want {
			t.Errorf("%q: ReadOnly = %v, want %v", raw, v.ReadOnly, want)
		}
	}
}
