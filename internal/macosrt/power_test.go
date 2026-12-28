package macosrt

import (
	"errors"
	"testing"
)

func TestReadinessReadsSettings(t *testing.T) {
	got := Readiness(ReadinessDeps{
		GOOS: "darwin", Home: "/Users/x",
		Output: func(name string, _ ...string) (string, error) {
			switch name {
			case "pmset":
				return " sleep                1 (sleep prevented by x)\n autorestart          1\n", nil
			case "fdesetup":
				return "FileVault is On.\n", nil
			}
			return "", errors.New("unset")
		},
		Exists: func(string) bool { return false },
	})
	want := []string{StatusWarn, StatusOK, StatusWarn, StatusWarn, StatusWarn}
	for i, r := range got {
		if r.Status != want[i] {
			t.Fatalf("%s = %s, want %s", r.Code, r.Status, want[i])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d checks", len(got))
	}
}
