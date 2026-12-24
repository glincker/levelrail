package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type copyFakeNode struct {
	labels  map[string]string
	taints  []apiclient.NodeTaint
	limits  apiclient.NodeThresholdValues
	reserve []apiclient.NodeCapacityReservation
	apps    []apiclient.NodePlacedResource
}

type copyFake struct {
	nodes  map[string]*copyFakeNode
	fail   map[string]int // section of a write to status
	drop   bool           // apply a label write, then close without an answer
	drift  bool           // the target's labels change after the first read
	reads  int
	writes []string
}

func newCopyFake(t *testing.T) (*copyFake, string) {
	t.Helper()
	cpu := 70
	f := &copyFake{fail: map[string]int{}, nodes: map[string]*copyFakeNode{
		"a": {
			labels:  map[string]string{"disk": "ssd", "region": "eu", "arch": "amd64"},
			taints:  []apiclient.NodeTaint{{Key: "dedicated", Value: "gpu", Effect: "NoExecute"}},
			limits:  apiclient.NodeThresholdValues{CPUPercent: &cpu},
			reserve: []apiclient.NodeCapacityReservation{{Purpose: "os", CPUMilli: 200, MemoryBytes: 512 << 20}},
		},
		"b": {labels: map[string]string{"site": "lab", "region": "us"}},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/nodes":
			writeJSONResp(w, http.StatusOK, []apiclient.NodeResource{{ID: "a", Name: "alpha"}, {ID: "b", Name: "bravo"}})
			return
		case "/api/v1/nodes/allocations":
			writeJSONResp(w, http.StatusOK, apiclient.NodeAllocations{})
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/nodes/"), "/")
		n := f.nodes[parts[0]]
		if n == nil || len(parts) < 2 {
			http.NotFound(w, r)
			return
		}
		sub := parts[1]
		if r.Method == http.MethodPut {
			f.writes = append(f.writes, sub)
			if code := f.fail[sub]; code != 0 {
				writeJSONResp(w, code, map[string]string{"error": "refused by server"})
				return
			}
		}
		put := r.Method == http.MethodPut
		switch sub {
		case "labels":
			if put {
				var body apiclient.NodeLabels
				_ = json.NewDecoder(r.Body).Decode(&body)
				n.labels = body.Labels
				if f.drop {
					panic(http.ErrAbortHandler)
				}
			} else if f.drift && parts[0] == "b" {
				if f.reads++; f.reads > 1 {
					n.labels["disk"] = "hdd"
				}
			}
			writeJSONResp(w, http.StatusOK, apiclient.NodeLabels{Labels: n.labels})
		case "taints":
			if put {
				var body apiclient.NodeTaints
				_ = json.NewDecoder(r.Body).Decode(&body)
				n.taints = body.Taints
			}
			writeJSONResp(w, http.StatusOK, apiclient.NodeTaints{Taints: n.taints})
		case "thresholds":
			if put {
				n.limits = apiclient.NodeThresholdValues{}
				_ = json.NewDecoder(r.Body).Decode(&n.limits)
			}
			writeJSONResp(w, http.StatusOK, apiclient.NodeThresholds{Override: n.limits})
		case "reservations":
			if put {
				res := apiclient.NodeCapacityReservation{Purpose: parts[2]}
				_ = json.NewDecoder(r.Body).Decode(&res)
				n.reserve = append(n.reserve, res)
			}
			writeJSONResp(w, http.StatusOK, apiclient.NodeReservations{Reservations: n.reserve})
		case "resources":
			writeJSONResp(w, http.StatusOK, apiclient.NodeResources{Resources: n.apps})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func runCopySettings(url string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	full := append([]string{"nodes", "copy-settings"}, args...)
	code := run("levelrail-cli", append(full, "--api-url", url, "--token", "t"), &out, &errb, envMap())
	return code, out.String(), errb.String()
}

func TestNodesCopySettings(t *testing.T) {
	busy := []apiclient.NodePlacedResource{{Kind: "app", Name: "web"}}
	all := []string{"labels", "thresholds", "reservations"}
	cases := []struct {
		name   string
		setup  func(f *copyFake)
		args   []string
		code   int
		writes []string
		want   []string
	}{
		{name: "merges and leaves taints out", args: []string{"alpha", "bravo", "--yes"}, code: exitOK, writes: all,
			want: []string{"pass --include-taints", "describes one server", "only on the target"}},
		{name: "dry run", args: []string{"a", "b", "--dry-run"}, code: exitOK, want: []string{"dry run: nothing was changed"}},
		{name: "no confirmation", args: []string{"a", "b"}, code: exitValidation},
		{name: "same server", args: []string{"a", "alpha", "--yes"}, code: exitValidation},
		{name: "only taints without the flag", args: []string{"a", "b", "--only", "taints", "--yes"}, code: exitValidation},
		{name: "taint on an empty server", args: []string{"a", "b", "--include-taints", "--only", "taints", "--yes"}, code: exitOK, writes: []string{"taints"}},
		{name: "NoExecute on a busy server", setup: func(f *copyFake) { f.nodes["b"].apps = busy },
			args: []string{"a", "b", "--include-taints", "--only", "taints", "--yes"}, code: exitCheckFailed,
			want: []string{"held_back", "nodes taint b dedicated=gpu:NoExecute", "app web"}},
		{name: "autoscale is never copied", setup: func(f *copyFake) { f.nodes["a"].labels = map[string]string{"autoscale": "on"} },
			args: []string{"a", "b", "--only", "labels", "--yes"}, code: exitOK, want: []string{"autoscale label", "destroy an idle server"}},
		{name: "untrusted pool is held back", setup: func(f *copyFake) {
			f.nodes["a"].labels, f.nodes["b"].labels = map[string]string{"pool": "trusted"}, map[string]string{"pool": "untrusted"}
		}, args: []string{"a", "b", "--only", "labels", "--yes"}, code: exitCheckFailed, want: []string{"held_back", "nodes build-pool b trusted"}},
		{name: "other pool change is named", setup: func(f *copyFake) { f.nodes["a"].labels = map[string]string{"pool": "untrusted"} },
			args: []string{"a", "b", "--only", "labels", "--yes"}, code: exitOK, writes: []string{"labels"}, want: []string{"changes which pipelines run here"}},
		{name: "reservation refused", setup: func(f *copyFake) { f.fail["reservations"] = http.StatusConflict },
			args: []string{"a", "b", "--yes"}, code: exitAPIError, writes: all, want: []string{"refused by server"}},
		{name: "stops on 403", setup: func(f *copyFake) { f.fail["labels"] = http.StatusForbidden },
			args: []string{"a", "b", "--yes"}, code: exitAPIError, writes: []string{"labels"}, want: []string{"not_tried"}},
		{name: "changed since the plan", setup: func(f *copyFake) { f.drift = true },
			args: []string{"a", "b", "--only", "labels", "--yes"}, code: exitCheckFailed, want: []string{"changed_since_plan"}},
		{name: "lost answer is read back", setup: func(f *copyFake) { f.drop = true },
			args: []string{"a", "b", "--only", "labels", "--yes"}, code: exitOK, writes: []string{"labels"}, want: []string{"confirmed by reading again"}},
		{name: "5xx is unclear", setup: func(f *copyFake) { f.fail["labels"] = http.StatusBadGateway },
			args: []string{"a", "b", "--only", "labels", "--yes"}, code: exitAPIError, writes: []string{"labels"}, want: []string{"unclear"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, url := newCopyFake(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			code, out, errOut := runCopySettings(url, tc.args...)
			if code != tc.code {
				t.Fatalf("exit = %d, want %d\n%s%s", code, tc.code, out, errOut)
			}
			if !slices.Equal(f.writes, tc.writes) {
				t.Errorf("writes = %v, want %v", f.writes, tc.writes)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("stdout misses %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestNodesCopySettingsRepeatIsSafe(t *testing.T) {
	f, url := newCopyFake(t)
	if code, out, errOut := runCopySettings(url, "a", "b", "--yes"); code != exitOK {
		t.Fatalf("first run exit = %d\n%s%s", code, out, errOut)
	}
	got := f.nodes["b"].labels
	for k, v := range map[string]string{"disk": "ssd", "site": "lab", "region": "us"} {
		if got[k] != v {
			t.Errorf("label %s = %q, want %q", k, got[k], v)
		}
	}
	if _, ok := got["arch"]; ok {
		t.Error("the arch label was copied")
	}
	f.writes = nil
	code, out, errOut := runCopySettings(url, "a", "b", "--yes", "--json")
	var res copyResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s%s", err, out, errOut)
	}
	if code != exitOK || len(f.writes) != 0 {
		t.Errorf("second run exit = %d, writes = %v", code, f.writes)
	}
}
