package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/plugin/cloudcontract"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

func TestReadinessProbes(t *testing.T) {
	cases := []struct {
		name    string
		answers map[string]int // path suffix -> status
		want    map[string]pluginpb.ReadinessState
		detail  string
	}{
		{"all reads allowed", nil, map[string]pluginpb.ReadinessState{checkCredential: stOK, "probe_instance_read": stOK, "probe_billing": stOK}, "Allowed"},
		{"billing denied names the set", map[string]int{billingPath: 403}, map[string]pluginpb.ReadinessState{"probe_billing": stBlocked, "probe_sizes": stOK}, "missing BillingReadOnly (read billing)"},
		{"block denied names the set", map[string]int{"/volumes": 403}, map[string]pluginpb.ReadinessState{"probe_block_read": stBlocked, "probe_instance_read": stOK}, "missing BlockStorageFullAccess"},
		{"instances denied keeps the key valid", map[string]int{"/servers": 403}, map[string]pluginpb.ReadinessState{checkCredential: stOK, "probe_instance_read": stBlocked}, "missing InstancesFullAccess"},
		{"server error is unknown", map[string]int{billingPath: 500}, map[string]pluginpb.ReadinessState{"probe_billing": stUnknown}, "not checked"},
		{"bad key stops early", map[string]int{"/servers": 401}, map[string]pluginpb.ReadinessState{checkCredential: stBlocked}, "rejected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var writes []string
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					mu.Lock()
					writes = append(writes, r.Method+" "+r.URL.Path)
					mu.Unlock()
				}
				for suffix, code := range tc.answers {
					if strings.HasSuffix(r.URL.Path, suffix) && !strings.Contains(r.URL.Path, "/products/") {
						w.WriteHeader(code)
						_, _ = w.Write([]byte(`{"type":"permissions_denied","details":[{"action":"read","resource":"billing"}]}`))
						return
					}
				}
				_, _ = w.Write([]byte(`{}`))
			}))
			defer hs.Close()
			c := cloudcontract.Dial(t, &service{cl: newClient(hs.URL)})
			res, err := c.DescribeReadiness(context.Background(), &pluginpb.DescribeReadinessRequest{
				Credential: []byte(`{"secret_key":"` + goodKey + `","project_id":"` + projectID + `"}`), Region: "fr-par-1",
			})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]pluginpb.ReadinessState{}
			details := ""
			for _, ck := range res.GetChecks() {
				got[ck.GetId()] = ck.GetState()
				details += ck.GetDetail() + "\n"
			}
			for id, want := range tc.want {
				if got[id] != want {
					t.Fatalf("%s = %v, want %v (all %v)", id, got[id], want, got)
				}
			}
			if !strings.Contains(details, tc.detail) || strings.Contains(details, goodKey) {
				t.Fatalf("details = %q", details)
			}
			if len(writes) != 0 {
				t.Fatalf("a probe wrote: %v", writes)
			}
		})
	}
}
