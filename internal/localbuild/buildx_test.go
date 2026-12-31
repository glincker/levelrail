package localbuild

import (
	"context"
	"testing"
)

func TestHasBuildx(t *testing.T) {
	ctx := context.Background()
	if !HasBuildx(ctx, "true") || HasBuildx(ctx, "false") || HasBuildx(ctx, "/no/such/docker") {
		t.Fatal("wrong answer")
	}
}
