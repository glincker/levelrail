package databackup

import (
	"strings"
	"testing"
)

func TestVolumeLabelNamesTheApp(t *testing.T) {
	id := strings.Repeat("ab", 32)
	inv := Inventory{
		Volumes:    []Volume{{Name: id, Mountpoint: "/v/x"}},
		Containers: []Container{{Name: "web-1", App: "web", Volumes: []string{"/v/x"}}},
	}
	for name, want := range map[string]string{id: "volume of web (abababababab)", "data": "volume data", strings.Repeat("cd", 32): "unnamed volume cdcdcdcdcdcd"} {
		if got := inv.VolumeLabel(name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
