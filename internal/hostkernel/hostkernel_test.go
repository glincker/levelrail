package hostkernel

import (
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	id := strings.Repeat("a", 64)
	now := time.Now()
	at := func(m string) Record { return Record{At: now, Message: m} }
	got := Parse([]Record{
		at("oom-kill:constraint=CONSTRAINT_MEMCG,oom_memcg=/system.slice/docker-" + id + ".scope,task_memcg=/system.slice/docker-" + id + ".scope,task=node,pid=42,uid=0"),
		at("Memory cgroup out of memory: Killed process 42 (node) total-vm:1kB"),
		at("I/O error, dev sda, sector 100 op 0x0:(READ)"),
		at("I/O error, dev sda, sector 200 op 0x0:(READ)"),
		at("EXT4-fs (sda1): Remounting filesystem read-only"),
		at("eth0: link up"),
		{At: now.Add(-48 * time.Hour), Message: "Out of memory: Killed process 1 (old)"},
	}, now.Add(-time.Hour))
	if len(got) != 3 {
		t.Fatalf("events = %+v, want 3", got)
	}
	byKind := map[string]Event{}
	for _, e := range got {
		byKind[e.Kind] = e
	}
	if e := byKind[KindOOMKill]; e.ContainerID != id || e.Process != "node" {
		t.Errorf("oom = %+v", e)
	}
	if e := byKind[KindDiskError]; e.Device != "sda" || e.Count != 2 {
		t.Errorf("disk = %+v", e)
	}
	if e := byKind[KindReadOnlyRemount]; e.Device != "sda1" {
		t.Errorf("read only = %+v", e)
	}
}

func TestParseKmsg(t *testing.T) {
	boot := time.Unix(1000, 0)
	r, ok := parseKmsg("6,1,2000000,-;hello\n SUBSYSTEM=block", boot)
	if !ok || r.Message != "hello" || !r.At.Equal(boot.Add(2*time.Second)) {
		t.Fatalf("record = %+v ok=%v", r, ok)
	}
}
