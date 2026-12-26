package api

import (
	"context"
	"testing"
)

func TestOverdueCheckWithoutSchedulesIsOK(t *testing.T) {
	rt, _ := newTestRouter(t)
	if c := rt.doctorCheckBackupFreshness(context.Background()); c.Status != doctorStatusOK {
		t.Fatalf("check = %+v", c)
	}
}
