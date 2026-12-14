package backup

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestJudgeRestore(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   restoreVerdictInput
		want string
	}{
		{"checksum mismatch fails", restoreVerdictInput{ChecksumRecorded: true, ChecksumMismatch: true, Probe: &ProbeResult{TableCount: 3}}, store.RestoreVerdictFail},
		{"zero tables of a non-empty backup fails", restoreVerdictInput{ChecksumRecorded: true, BackupSizeBytes: 2048, Probe: &ProbeResult{}}, store.RestoreVerdictFail},
		{"zero tables of an empty backup passes", restoreVerdictInput{ChecksumRecorded: true, Probe: &ProbeResult{}}, store.RestoreVerdictPass},
		{"probe error fails", restoreVerdictInput{ChecksumRecorded: true, ProbeErr: errors.New("timeout")}, store.RestoreVerdictFail},
		{"matched with tables passes", restoreVerdictInput{ChecksumRecorded: true, BackupSizeBytes: 2048, Probe: &ProbeResult{TableCount: 4, RowEstimate: 90}}, store.RestoreVerdictPass},
		{"no probe passes on checksum", restoreVerdictInput{ChecksumRecorded: true, BackupSizeBytes: 2048}, store.RestoreVerdictPass},
	}
	for _, tc := range cases {
		got, reason := judgeRestore(tc.in)
		if got != tc.want || reason == "" {
			t.Errorf("%s: judgeRestore() = %q, %q, want %q with a reason", tc.name, got, reason, tc.want)
		}
	}
}

func TestParseProbeOutput(t *testing.T) {
	t.Parallel()
	if r, err := parseProbeOutput("3,120\n"); err != nil || r.TableCount != 3 || r.RowEstimate != 120 {
		t.Errorf("comma output = %+v, %v", r, err)
	}
	if r, err := parseProbeOutput("2\t7\n"); err != nil || r.TableCount != 2 || r.RowEstimate != 7 {
		t.Errorf("tab output = %+v, %v", r, err)
	}
	if _, err := parseProbeOutput("oops"); err == nil {
		t.Error("garbage output parsed")
	}
}

func TestReverifyGuardAdmitsOneRunPerRestore(t *testing.T) {
	t.Parallel()
	var g reverifyGuard
	release, ok := g.tryAcquire("rsh_1")
	if !ok {
		t.Fatal("first acquire refused")
	}
	if _, ok := g.tryAcquire("rsh_1"); ok {
		t.Fatal("second acquire of the same restore admitted")
	}
	if rel2, ok := g.tryAcquire("rsh_2"); !ok {
		t.Fatal("another restore refused")
	} else {
		rel2()
	}
	release()
	if rel, ok := g.tryAcquire("rsh_1"); !ok {
		t.Fatal("acquire after release refused")
	} else {
		rel()
	}
}
