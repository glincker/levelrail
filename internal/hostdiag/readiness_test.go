package hostdiag

import (
	"errors"
	"testing"
	"time"
)

type fakeReader map[string]string

func (f fakeReader) ReadFile(name string) ([]byte, error) {
	if v, ok := f[name]; ok {
		return []byte(v), nil
	}
	return nil, errors.New("missing")
}

func TestCheckSysctl(t *testing.T) {
	const p = "/proc/sys/vm/max_map_count"
	cases := []struct {
		name, goos string
		r          fakeReader
		want       string
		fix        bool
	}{
		{"low", "linux", fakeReader{p: "65530\n"}, StatusWarn, true},
		{"enough", "linux", fakeReader{p: "262144\n"}, StatusOK, false},
		{"unreadable", "linux", fakeReader{}, StatusUnknown, false},
		{"garbage", "linux", fakeReader{p: "x"}, StatusUnknown, false},
		{"darwin", "darwin", fakeReader{p: "1"}, StatusNA, false},
	}
	for _, c := range cases {
		got := CheckSysctl(c.r, c.goos, CheckMaxMapCount, 262144)
		if got.Status != c.want || (got.Fix != "") != c.fix {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if fix := CheckSysctl(fakeReader{p: "1"}, "linux", CheckMaxMapCount, 262144).Fix; fix == "" || !contains(fix, "sysctl -w vm.max_map_count=262144") || !contains(fix, "/etc/sysctl.d/") {
		t.Errorf("fix text: %q", fix)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestCheckOSEOL(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	rel := func(id, v string) fakeReader {
		return fakeReader{"/etc/os-release": "ID=" + id + "\nVERSION_ID=\"" + v + "\"\n"}
	}
	cases := []struct {
		name string
		r    fakeReader
		want string
	}{
		{"ubuntu 20.04 past", rel("ubuntu", "20.04"), StatusWarn},
		{"ubuntu 24.04 fine", rel("ubuntu", "24.04"), StatusOK},
		{"debian 11 within window", rel("debian", "11.9"), StatusWarn},
		{"unknown release", rel("ubuntu", "26.04"), StatusUnknown},
		{"no file", fakeReader{}, StatusUnknown},
	}
	for _, c := range cases {
		if got := CheckOSEOL(c.r, "linux", now, 90); got.Status != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if CheckOSEOL(fakeReader{}, "windows", now, 90).Status != StatusNA {
		t.Error("windows must be not applicable")
	}
}

func TestCheckClockSyncAndEvaluate(t *testing.T) {
	r := fakeReader{"/run/systemd/timesync/synchronized": ""}
	if CheckClockSync(r, "linux").Status != StatusOK || CheckClockSync(fakeReader{}, "linux").Status != StatusUnknown {
		t.Error("clock sync verdicts")
	}
	if n := len(Evaluate(fakeReader{}, "linux", time.Now(), Thresholds{})); n != 5 {
		t.Errorf("results = %d, want 5", n)
	}
}

func TestValidRequirementCheck(t *testing.T) {
	if !ValidRequirementCheck(CheckMaxMapCount) || ValidRequirementCheck("clock_sync") {
		t.Error("only sysctl checks are valid requirements")
	}
}

func TestJudgeOSEOLUsesMajorForDebian(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	if got := JudgeOSEOL("debian", "10.13", now, 90); got.Status != StatusWarn || got.Value != "debian 10" {
		t.Errorf("got %+v", got)
	}
}
