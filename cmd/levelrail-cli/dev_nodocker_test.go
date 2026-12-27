package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/localmode"
)

func TestDevNoDockerHint(t *testing.T) {
	noDocker := fmt.Errorf("%w: start it", localmode.ErrDockerUnreachable)
	tests := []struct {
		name, goos, gate, want string
		err                    error
	}{
		{"mac gate off", "darwin", "", "APP_VM_EXPERIMENTAL=on app vm init", noDocker},
		{"mac gate on", "darwin", "on", ": app vm init", noDocker},
		{"linux", "linux", "", "", noDocker},
		{"other error", "darwin", "", "", errors.New("boom")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := func(string) (string, bool) { return tt.gate, tt.gate != "" }
			got := devNoDockerHint("app", tt.goos, tt.err, env)
			if (tt.want == "") != (got == "") || !strings.HasSuffix(got, tt.want) {
				t.Fatalf("hint = %q, want suffix %q", got, tt.want)
			}
		})
	}
}
