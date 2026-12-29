package attention

import (
	"context"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Check and risk names matching internal/fixit, which clients do not import.
const (
	diskSpaceCheckID = "disk_space"
	riskSafe         = "safe"
	// RiskDeletes is a fix that removes data and needs its own confirmation.
	RiskDeletes = "deletes"
)

// OneStepFix returns the only fix "attention fix" may apply for a check.
func OneStepFix(fixes []apiclient.Fix, check string) (apiclient.Fix, bool) {
	// ref: 19bccc144ab0
	var matches []apiclient.Fix
	for _, x := range fixes {
		if check != "" && x.CheckID == check && x.Kind == "auto" && (x.Risk == riskSafe || x.Risk == RiskDeletes) && x.Param == nil && x.Blocked == "" {
			matches = append(matches, x)
		}
	}
	if len(matches) != 1 {
		return apiclient.Fix{}, false
	}
	return matches[0], true
}

// markDoctorFixes stops doctor and disk items from offering a fix that does
// not exist. A failed lookup offers none.
func markDoctorFixes(ctx context.Context, client *apiclient.Client, items []Item) {
	var fixes []apiclient.Fix
	asked := false
	for i := range items {
		it := &items[i]
		check := ""
		switch it.Kind {
		case "doctor":
			check = it.Params["code"]
		case "disk":
			check = diskSpaceCheckID
		default:
			continue
		}
		if !asked {
			asked = true
			fixes, _ = client.ListFixes(ctx, "", false)
		}
		fix, ok := OneStepFix(fixes, check)
		if !ok {
			it.Command = ClientCommand + " doctor"
		}
		it.NoBulk = !ok || fix.Risk == RiskDeletes
	}
}
