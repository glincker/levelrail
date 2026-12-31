package main

import (
	"context"
	"testing"
)

func TestHasBuildx(t *testing.T) {
	ctx := context.Background()
	if !hasBuildx(ctx, "true") || hasBuildx(ctx, "false") || hasBuildx(ctx, "/no/such/docker") {
		t.Fatal("wrong answer")
	}
}
