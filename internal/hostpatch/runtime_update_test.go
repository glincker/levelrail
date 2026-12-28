package hostpatch

import "testing"

func TestRuntimePreflight(t *testing.T) {
	ok := RuntimeFacts{Systemd: true, LiveRestoreKnown: true, ContainersRead: true, FreeBytes: 10, MinFreeBytes: 5}
	if RuntimeBlocked(RuntimePreflight(ok)) {
		t.Error("healthy host blocked")
	}
	stays := ok
	stays.NoRestart = []string{"db"}
	if !RuntimeBlocked(RuntimePreflight(stays)) {
		t.Error("a container that stays down must block")
	}
	stays.LiveRestore = true
	if RuntimeBlocked(RuntimePreflight(stays)) {
		t.Error("live-restore keeps it running")
	}
	unread := ok
	unread.ContainersRead = false
	if !RuntimeBlocked(RuntimePreflight(unread)) {
		t.Error("unknown containers must block")
	}
	if got := RuntimeOnly([]Package{{Name: "vim"}, {Name: "docker-ce", ContainerRuntime: true}}); len(got) != 1 {
		t.Errorf("runtime only = %v", got)
	}
}
