package main

import (
	"context"
	"testing"
)

func TestStorageCostLineWithExplicitPrice(t *testing.T) {
	if got := storageCostLine(context.Background(), nil, 10<<30, 0.02); got != "estimated cost: 0.20 per month" {
		t.Fatalf("got %q", got)
	}
}
