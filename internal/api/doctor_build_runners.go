package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// doctorCheckBuildRunnersLeftover warns when the elastic module is off but elastic runner servers are still recorded.
func (rt *Router) doctorCheckBuildRunnersLeftover(ctx context.Context) doctorCheckResource {
	const code, name = "build_runners_leftover", "Elastic build runners"
	rs := rt.RuntimeSettings()
	if rs == nil || rt.nodeProvisions == nil || rs.Bool(ctx, KeyElasticRunnersEnabled) {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "No elastic runner is left behind."}
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "Elastic runner records could not be read."}
	}
	left := 0
	for _, p := range rows {
		if p.Elastic && provisionCountsAgainstCap(p) && p.Status != store.NodeProvisionStatusDestroyed {
			left++
		}
	}
	if left == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "No elastic runner is left behind."}
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message: fmt.Sprintf("The elastic runner module is off but %d runner server(s) are still recorded and may still bill until they are idle past the limit", left),
		Fix:     "Leave the runners to be removed once idle, or destroy them from the nodes page.",
	}
}
