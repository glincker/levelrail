package application

import (
	"context"
	"strings"
	"testing"
)

func TestPortFailureHint(t *testing.T) {
	const two = procTCPListening8080 + "   1: 00000000:2328 00000000:0000 0A 00000000:00000000 00:00000000 0 0 2 1 0\n"
	const empty = "  sl  local_address rem_address   st tx_queue rx_queue\n"
	tests := []struct {
		name, table string
		port        int
		want        string
	}{
		{"nothing listens", empty, 80, "nothing is listening on the configured port 80"},
		{"several listeners", two, 80, "listens on port 8080, 9000 but the configured port is 80"},
		{"configured port bound", procTCPListening8080, 8080, ""},
		{"no port configured", empty, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := portFailureHint(context.Background(), &fakeRuntime{execOutput: tt.table}, "c1", tt.port)
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Fatalf("hint = %q, want it to contain %q", got, tt.want)
			}
		})
	}
}
