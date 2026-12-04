package build

import (
	"strings"
	"testing"
)

func poolNode(id string, labels map[string]string) NodeInfo {
	return NodeInfo{ID: id, Name: id, Online: true, AcceptsBuildWorkloads: true, Labels: labels}
}

func poolIDs(ns []NodeInfo) string {
	var ids []string
	for _, n := range ns {
		if n.Local {
			ids = append(ids, "cp")
		} else {
			ids = append(ids, n.ID)
		}
	}
	return strings.Join(ids, ",")
}

func TestFilterPipelineNodes(t *testing.T) {
	t.Parallel()
	cp := NodeInfo{Local: true, Online: true, AcceptsBuildWorkloads: true}
	plain := []NodeInfo{cp, poolNode("a", nil), poolNode("b", map[string]string{"gpu": "yes"})}
	pooled := []NodeInfo{cp, poolNode("t", map[string]string{PoolLabel: PoolTrusted}), poolNode("u", map[string]string{PoolLabel: PoolUntrusted, "gpu": "yes"}), poolNode("n", nil)}
	trustedOnly := []NodeInfo{cp, poolNode("t", map[string]string{PoolLabel: PoolTrusted})}
	for _, tc := range []struct {
		name     string
		nodes    []NodeInfo
		labels   map[string]string
		isolated bool
		want     string
		required bool
		missing  string
	}{
		{"no pools trusted", plain, nil, false, "cp,a,b", false, ""},
		{"no pools untrusted", plain, nil, true, "cp,a,b", false, ""},
		{"trusted pool only, untrusted unchanged", trustedOnly, nil, true, "cp,t", false, ""},
		{"untrusted goes to untrusted pool", pooled, nil, true, "u", true, ""},
		{"trusted avoids untrusted pool", pooled, nil, false, "cp,t,n", false, ""},
		{"labels exclude control plane", plain, map[string]string{"gpu": ""}, false, "b", true, ""},
		{"missing label", plain, map[string]string{"arch": "arm64"}, false, "", true, "arch=arm64"},
		{"label only in untrusted pool", pooled, map[string]string{"gpu": ""}, false, "", true, "gpu"},
		{"untrusted pool lacks label", pooled, map[string]string{"x": ""}, true, "", true, "untrusted pool"},
	} {
		got := FilterPipelineNodes(tc.nodes, tc.labels, tc.isolated)
		if poolIDs(got.Nodes) != tc.want || got.Required != tc.required {
			t.Errorf("%s: nodes=%q required=%v", tc.name, poolIDs(got.Nodes), got.Required)
		}
		if (tc.missing == "") != (got.Missing == "") || !strings.Contains(got.Missing, tc.missing) {
			t.Errorf("%s: missing=%q", tc.name, got.Missing)
		}
	}
}

func TestCheckPipelineNode(t *testing.T) {
	t.Parallel()
	labels := map[string]map[string]string{"t": {PoolLabel: PoolTrusted}, "u": {PoolLabel: PoolUntrusted}}
	for _, tc := range []struct {
		node     string
		isolated bool
		ok       bool
	}{{"u", true, true}, {"t", true, false}, {"", true, false}, {"other", true, false}, {"u", false, false}, {"t", false, true}, {"", false, true}} {
		if err := CheckPipelineNode(labels, tc.node, tc.isolated); (err == nil) != tc.ok {
			t.Errorf("node %q isolated=%v: err=%v", tc.node, tc.isolated, err)
		}
	}
	if err := CheckPipelineNode(nil, "", true); err != nil {
		t.Errorf("no pools: %v", err)
	}
}

func TestBuildsSkipUntrustedPool(t *testing.T) {
	t.Parallel()
	nodes := []NodeInfo{poolNode("u", map[string]string{PoolLabel: PoolUntrusted})}
	if d := ChooseBuildNode(nodes, Query{App: "x"}, Policy{}); d.Node != "" {
		t.Fatalf("app build went to the untrusted pool: %+v", d)
	}
	if d := PlacePipelineJob(nodes, Query{App: "x", AllowUntrustedPool: true}, Policy{}); d.Node != "u" {
		t.Fatalf("isolated job not placed: %+v", d)
	}
}
