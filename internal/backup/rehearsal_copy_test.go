package backup

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestFailureTextDropsCommandOutput(t *testing.T) {
	err := fmt.Errorf("restore: %w", &docker.ExecExitError{ExitCode: 3, Stderr: "ERROR: duplicate key (jane@example.com)"})
	if got := FailureText(err); strings.Contains(got, "jane") || !strings.Contains(got, "code 3") {
		t.Errorf("FailureText = %q", got)
	}
	if got := FailureText(errors.New("download failed")); got != "download failed" {
		t.Errorf("FailureText = %q", got)
	}
}
