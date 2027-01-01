package api

import (
	"encoding/json"

	"github.com/glincker/levelrail/internal/spec"
)

// cloneRuntime deep-copies the options so an edited clone never aliases its source.
// Fixed subnets and addresses are dropped: the source already holds them, so the clone would collide.
func cloneRuntime(r *spec.RuntimeOptions) *spec.RuntimeOptions {
	if r == nil {
		return nil
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil
	}
	var out spec.RuntimeOptions
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	for i := range out.Networks {
		n := &out.Networks[i]
		n.Subnet, n.Gateway, n.IPv4Address = "", "", ""
	}
	return &out
}
