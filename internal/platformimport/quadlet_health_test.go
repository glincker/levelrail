package platformimport

import (
	"slices"
	"testing"
)

func TestQuadletHealthCmdMapsToValidExecProbe(t *testing.T) {
	cases := []struct {
		name, cmd string
		want      []string
	}{
		{"shell form keeps operators in one string", "CMD-SHELL wget -qO- 'http://127.0.0.1:1729/healthz' || exit 1",
			[]string{"/bin/sh", "-c", "wget -qO- 'http://127.0.0.1:1729/healthz' || exit 1"}},
		{"plain exec form stays argv", "CMD curl -f http://localhost:3000/", []string{"curl", "-f", "http://localhost:3000/"}},
		{"bare command runs through sh", "curl -f http://localhost:3000/", []string{"/bin/sh", "-c", "curl -f http://localhost:3000/"}},
		{"NONE disables", "NONE", nil},
	}
	for _, c := range cases {
		in, err := ParseQuadletUnits([]QuadletUnit{{Name: "web.container", Data: []byte("[Container]\nImage=ghcr.io/example/web:1\nHealthCmd=" + c.cmd + "\n")}}, "quadlet")
		if err != nil || len(in.Apps) != 1 {
			t.Fatalf("%s: %+v, %v", c.name, in, err)
		}
		if !slices.Equal(in.Apps[0].HealthExec, c.want) {
			t.Errorf("%s: HealthExec = %q, want %q", c.name, in.Apps[0].HealthExec, c.want)
		}
	}
	if argv, note := quadletHealthExec("CMD-SHELL"); argv != nil || note == "" {
		t.Errorf("empty shell command = %q, %q, want a note", argv, note)
	}
}
