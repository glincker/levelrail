package main

import "testing"

func TestThroughputFlagsApply(t *testing.T) {
	var res serviceResources
	if err := (throughputFlags{ioRead: "50Mi", ioWrite: "1Mi", netMbit: 100}).apply(&res); err != nil {
		t.Fatal(err)
	}
	if res.IOReadBps != 50<<20 || res.IOWriteBps != 1<<20 || res.NetMbit != 100 {
		t.Fatalf("got %+v", res)
	}
	if err := (throughputFlags{netMbit: -1}).apply(&res); err == nil {
		t.Fatal("negative net-mbit must fail")
	}
	if err := (throughputFlags{ioRead: "bogus"}).apply(&res); err == nil {
		t.Fatal("bad size must fail")
	}
}

func TestApplyReadOnlyRoot(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		value   string
		start   *bool
		want    *bool
		wantErr bool
	}{
		{value: "", start: &on, want: &on},
		{value: "on", start: nil, want: &on},
		{value: "off", start: &on, want: &off},
		{value: "inherit", start: &on, want: nil},
		{value: "yes", start: &on, want: &on, wantErr: true},
	} {
		res := serviceResources{MemoryBytes: 1 << 20, CPUSetCPUs: "0-1", ReadOnlyRootfs: tc.start}
		err := applyReadOnlyRoot(&res, tc.value)
		if (err != nil) != tc.wantErr {
			t.Fatalf("%q: err = %v", tc.value, err)
		}
		got := res.ReadOnlyRootfs
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%q: read only root = %v, want %v", tc.value, got, tc.want)
		}
		if res.MemoryBytes != 1<<20 || res.CPUSetCPUs != "0-1" {
			t.Errorf("%q: other resources changed: %+v", tc.value, res)
		}
	}
}
