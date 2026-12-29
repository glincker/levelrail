package cloudflarehub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestProtectPlanPutsSignInBeforeReachability(t *testing.T) {
	p := BuildProtectPlan("p1", ProtectPlanInput{Hostname: "p.example.com", Zone: "example.com"}, ProtectFacts{Hostname: "p.example.com"}, []string{"/health"}, 10)
	at := func(id string) int { return slices.IndexFunc(p.Steps, func(s ProtectStep) bool { return s.ID == id }) }
	for _, access := range []string{StepAccessApp, StepAccessPolicy} {
		for _, reach := range []string{StepTunnel, StepDNS} {
			if at(access) < 0 || at(access) > at(reach) {
				t.Errorf("%s at %d must come before %s at %d", access, at(access), reach, at(reach))
			}
		}
	}
}

func TestProtectRevertKeepsSignInWhileHostIsReachableAndLeavesRepointedRule(t *testing.T) {
	var deleted []string
	puts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts++
		}
		if r.Method == http.MethodDelete {
			if r.URL.Path == "/zones/z1/dns_records/rec1" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			deleted = append(deleted, r.URL.Path)
		}
		out, _ := json.Marshal(map[string]any{"success": true, "result": map[string]any{"config": map[string]any{
			"ingress": []map[string]any{{"hostname": "p.example.com", "service": "http://someone-else"}, {"service": "http_status:404"}}}}})
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)
	a := &Applier{C: NewConsole("tok-" + t.Name()).WithBase(srv.URL), AccountID: "acc", Origin: "http://ours"}
	applied := func(id string, refs map[string]string) StoredStep {
		return StoredStep{RolloutStep: RolloutStep{ID: id, Status: StepStatusApplied}, Refs: refs}
	}
	// The stored order of an older rollout: reachability first, sign-in after it.
	st := &RolloutState{ZoneID: "z1", Steps: []StoredStep{
		applied(StepDNS, map[string]string{"record_id": "rec1"}),
		applied(StepAccessApp, map[string]string{"app_id": "app1"}),
	}}
	if n := a.Revert(context.Background(), st); n != 2 || len(deleted) != 0 || st.Step(StepAccessApp).Status != StepStatusFailed {
		t.Fatalf("failed=%d deleted=%v step=%+v", n, deleted, st.Step(StepAccessApp))
	}
	if err := a.unroute(context.Background(), "mine", "p.example.com", "http://ours"); err != nil || puts != 0 {
		t.Fatalf("repointed rule: err=%v puts=%d", err, puts)
	}
}
