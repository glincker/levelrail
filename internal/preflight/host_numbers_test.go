package preflight

import (
	"context"
	"strings"
	"testing"
)

func TestHideHostNumbersMemoryVerdicts(t *testing.T) {
	gib := int64(1 << 30)
	env := Env{HideHostNumbers: true, Memory: func(context.Context, string) (int64, int64, error) { return 7 * gib, 3 * gib, nil }}
	for mem, want := range map[int64]Status{gib: StatusPass, 4 * gib: StatusWarn, 8 * gib: StatusFail} {
		got := find(t, Run(context.Background(), Request{MemoryBytes: mem}, env), "memory")
		if got.Status != want {
			t.Errorf("%d: status = %s, want %s", mem, got.Status, want)
		}
		if strings.Contains(got.Reason, "7.0 GiB") || strings.Contains(got.Reason, "3.0 GiB") {
			t.Errorf("%d: reason shows host figures: %q", mem, got.Reason)
		}
	}
}
