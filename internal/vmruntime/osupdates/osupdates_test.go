package osupdates

import "testing"

func TestParse(t *testing.T) {
	sim := "Inst docker.io [1] (2 Ubuntu:26.04/resolute-security [arm64])\nInst vim [1] (2 Ubuntu:26.04/resolute-updates [arm64])\n"
	got := Parse([]byte(sim), []byte(`APT::Periodic::Unattended-Upgrade "1";`), []byte("yes\n"))
	if len(got.Security) != 1 || !got.RestartsApps || !got.Automatic || !got.RestartNeed {
		t.Fatalf("got %+v", got)
	}
	if got := Parse(nil, nil, []byte("no")); len(got.Security) != 0 || got.Automatic || got.RestartNeed {
		t.Fatalf("empty: %+v", got)
	}
}
