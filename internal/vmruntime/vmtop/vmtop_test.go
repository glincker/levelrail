package vmtop

import "testing"

func TestRank(t *testing.T) {
	stats := `{"Name":"web-1","CPUPerc":"5.0%","MemUsage":"100MiB / 1GiB"}
{"Name":"web-2","CPUPerc":"10.0%","MemUsage":"1GiB / 2GiB"}
{"Name":"db-main","CPUPerc":"1.0%","MemUsage":"512KiB / 1GiB"}`
	got := Rank([]byte(stats), []byte("web-1\tshop\nweb-2\tshop\ndb-main\t\n"), &Usage{Name: ServerName, CPUPercent: 2})
	if len(got) != 3 || got[0].Name != "app shop" || got[0].CPUPercent != 15 || got[0].MemoryMiB != 1124 || got[2].Name != "database main" {
		t.Fatalf("got %+v", got)
	}
}
