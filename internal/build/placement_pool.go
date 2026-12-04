package build

import (
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/placement"
)

// Pool label and values, defined with the other node label rules.
const (
	PoolLabel     = placement.PoolLabel
	PoolTrusted   = placement.PoolTrusted
	PoolUntrusted = placement.PoolUntrusted
)

// PipelineNodes is who may take one pipeline job.
type PipelineNodes struct {
	Nodes []NodeInfo
	// Required means labels or the untrusted pool rule the control plane out.
	Required bool
	// Missing names the label or pool no node can satisfy, empty otherwise.
	Missing string
}

// FilterPipelineNodes narrows nodes by a job's labels and the run's trust. Without
// pool labels and runs_on it returns every node, as before pools existed.
func FilterPipelineNodes(nodes []NodeInfo, labels map[string]string, isolated bool) PipelineNodes {
	// ref: fe6bf6564812
	pooled := false
	for _, n := range nodes {
		pooled = pooled || (!n.Local && n.Labels[PoolLabel] == PoolUntrusted)
	}
	out := PipelineNodes{Required: len(labels) > 0 || (isolated && pooled)}
	candidates := 0
	out.Nodes = filterNodes(nodes, func(n NodeInfo) bool {
		if n.Local {
			return !out.Required
		}
		if pooled && isolated != (n.Labels[PoolLabel] == PoolUntrusted) {
			return false
		}
		if !n.hasLabels(labels) {
			return false
		}
		if n.AcceptsBuildWorkloads && n.tier() != TrustPersonal {
			candidates++
		}
		return true
	})
	if !out.Required || candidates > 0 {
		return out
	}
	var why []string
	if len(labels) > 0 {
		why = append(why, "carries label(s) "+labelString(labels))
	} else {
		why = append(why, "accepts builds")
	}
	switch {
	case pooled && isolated:
		why = append(why, "in the untrusted pool (this run is untrusted)")
	case pooled:
		why = append(why, "outside the untrusted pool (trusted runs never use it)")
	}
	out.Missing = "no build node " + strings.Join(why, " ")
	return out
}

// CheckPipelineNode refuses a node whose pool does not fit the run. nodeID "" is the control plane.
func CheckPipelineNode(labels map[string]map[string]string, nodeID string, isolated bool) error {
	pooled := false
	for _, l := range labels {
		pooled = pooled || l[PoolLabel] == PoolUntrusted
	}
	if !pooled || isolated == (labels[nodeID][PoolLabel] == PoolUntrusted) {
		return nil
	}
	if !isolated {
		return fmt.Errorf("node %s is in the untrusted pool, which trusted runs never use", nodeID)
	}
	if nodeID == "" {
		return errors.New("untrusted runs do not run on the control plane while an untrusted node pool exists")
	}
	return fmt.Errorf("node %s is not in the untrusted pool, which this untrusted run requires", nodeID)
}
