package limadist

import "testing"

func TestJudgeVersion(t *testing.T) {
	for out, want := range map[string]Age{
		"limactl version 1.2.3\n":              AgeTooOld,
		"limactl version v2.0.0\n":             AgeBehind,
		"limactl version " + Version + "\n":    AgeUpToDate,
		"limactl version 99.0.0-12-gabc.dirty": AgeUpToDate,
		"limactl version HEAD-abc123":          AgeUnknown,
		"":                                     AgeUnknown,
	} {
		if _, got := JudgeVersion(out, "2.0.0"); got != want {
			t.Errorf("JudgeVersion(%q) = %s, want %s", out, got, want)
		}
	}
}
