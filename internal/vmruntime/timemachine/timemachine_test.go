package timemachine

import (
	"context"
	"strings"
	"testing"
)

func TestSetAndExcluded(t *testing.T) {
	var calls []string
	reply := "[Excluded]    /vm\n"
	run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		return []byte(reply), nil
	}
	ctx := context.Background()
	if err := Set(ctx, run, "/vm", true); err != nil {
		t.Fatal(err)
	}
	if got, err := Excluded(ctx, run, "/vm"); err != nil || !got {
		t.Fatalf("Excluded = %v, %v", got, err)
	}
	reply = "something else"
	if _, err := Excluded(ctx, run, "/vm"); err == nil {
		t.Fatal("unknown output must be an error")
	}
	if calls[0] != "addexclusion /vm" {
		t.Fatalf("calls = %v", calls)
	}
}
