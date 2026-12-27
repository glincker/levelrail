package diagnose

import "testing"

func TestLineEndings(t *testing.T) {
	tests := []struct {
		name, log string
		want      bool
	}{
		{"caret", "/bin/sh: ./start.sh: /bin/sh^M: bad interpreter: No such file or directory", true},
		{"env quoted", `/usr/bin/env: 'bash\r': No such file or directory`, true},
		{"env raw byte", "env: bash\r: No such file or directory", true},
		{"missing file", "sh: ./start.sh: No such file or directory", false},
		{"missing interpreter", "env: 'bash': No such file or directory", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(Input{RecentLogLines: logs(tc.log), Facts: Facts{HasExit: true, ExitCode: 127}})
			got := len(causes) > 0 && causes[0].Code == CauseScriptLineEndings
			if got != tc.want {
				t.Fatalf("causes = %v, want line endings first = %v", codes(causes), tc.want)
			}
		})
	}
}
