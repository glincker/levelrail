package api

import (
	"os"
	"runtime"
	"testing"
)

func TestDoctorCheckDataDirAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	dir := t.TempDir()
	rt := &Router{dataDir: dir}
	for mode, want := range map[os.FileMode]string{0o750: doctorStatusOK, 0o755: doctorStatusWarn} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if got := rt.doctorCheckDataDirAccess(t.Context()).Status; got != want {
			t.Errorf("mode %o: status = %q, want %q", mode, got, want)
		}
	}
}
