package backup

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunPreRestore(t *testing.T) {
	t.Parallel()
	if err := RunPreRestore(context.Background()); err != nil {
		t.Fatalf("no step: error = %v", err)
	}
	boom := errors.New("upload refused")
	ctx := WithPreRestore(context.Background(), func(context.Context) error { return boom })
	err := RunPreRestore(ctx)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "was not changed") {
		t.Fatalf("error = %v, want the step error marked as nothing changed", err)
	}
}
