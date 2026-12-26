package main

import "testing"

func TestPlanMonitorImport(t *testing.T) {
	sources, err := parseMonitorExport([]byte(`{"monitorList":[
		{"name":"web","type":"keyword","url":"https://a.test","keyword":"ok","interval":20},
		{"name":"db","type":"port","hostname":"db.test","port":"5432","active":0},
		{"name":"job","type":"push"},
		{"name":"Web","type":"ping","hostname":"a.test"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	rep := planMonitorImport(sources, nil)
	if len(rep.Monitors) != 2 || len(rep.Skipped) != 2 {
		t.Fatalf("got %+v", rep)
	}
	if m := rep.Monitors[0]; m.Contains != "ok" || m.IntervalSeconds != importMinInterval {
		t.Fatalf("got %+v", m)
	}
	if m := rep.Monitors[1]; m.Port != 5432 || m.Enabled == nil || *m.Enabled {
		t.Fatalf("got %+v", m)
	}
}

func TestParseMonitorExportRejectsOtherFiles(t *testing.T) {
	if _, err := parseMonitorExport([]byte(`{"x":1}`)); err == nil {
		t.Fatal("want an error")
	}
}
