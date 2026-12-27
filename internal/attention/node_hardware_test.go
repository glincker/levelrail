package attention

import "testing"

func TestNodeHardwareItemSeverity(t *testing.T) {
	it := NodeHardwareItem("n1", "worker", true, "RAID array is degraded: md2")
	if it.Severity != Critical || it.Class != ClassIncident || it.ID != "node_hardware:n1" || it.Link == "" || it.Title == "" {
		t.Errorf("got %+v", it)
	}
	if got := NodeHardwareItem("n1", "worker", false, "hot"); got.Severity != Warning {
		t.Errorf("early sign = %+v", got)
	}
}
