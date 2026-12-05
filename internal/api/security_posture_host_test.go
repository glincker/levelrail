package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/hostdiag"
)

func TestPostureHostHardening(t *testing.T) {
	report := hostdiag.HardeningReport{Checks: []hostdiag.HardeningCheck{
		{ID: hostdiag.CheckSSHPassword, Status: hostdiag.HardeningFail},
		{ID: hostdiag.CheckSSHRoot, Status: hostdiag.HardeningPass},
		{ID: hostdiag.CheckSecurityUpdates, Status: hostdiag.HardeningUnknown, Reason: hostdiag.ReasonContainer},
	}}
	items := hostHardeningRules(postureInput{Now: time.Now(), Hardening: &report})
	c := countPosture(items)
	if len(items) != 3 || c.High != 1 || c.Passing != 1 || c.Unknown != 0 || c.Unverified != 1 {
		t.Fatalf("items = %+v counts = %+v", items, c)
	}
	if got := hostHardeningRules(postureInput{}); got != nil {
		t.Fatalf("unwired = %+v", got)
	}
}
