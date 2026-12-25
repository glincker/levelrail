package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDeployApprovalsStepUp(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		var req struct {
			StepUp *apiclient.StepUpProof `json:"step_up"`
		}
		_ = json.Unmarshal(b, &req)
		if req.StepUp == nil {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"confirm","code":"step_up_required"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"a1","status":"rejected"}`))
	}))
	t.Cleanup(srv.Close)
	stubPrompts(t, "pw")

	var out, errb bytes.Buffer
	if code := run("lr", []string{"deploy-approvals", "reject", "a1", "--api-url", srv.URL}, &out, &errb, envMap()); code == exitOK {
		t.Fatalf("expected failure without the flag")
	}
	if !strings.Contains(errb.String(), "--step-up") || strings.Contains(bodies[0], "step_up") {
		t.Fatalf("hint/body wrong: %q %q", errb.String(), bodies[0])
	}

	out.Reset()
	errb.Reset()
	if code := run("lr", []string{"deploy-approvals", "reject", "a1", "--step-up", "--api-url", srv.URL}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(bodies[1], `"password":"pw"`) || strings.Contains(out.String()+errb.String(), "pw\n") {
		t.Fatalf("body = %q", bodies[1])
	}
}

func TestApprovalStepUpHintSessionOnly(t *testing.T) {
	err := approvalStepUpHint(&apiclient.APIError{StatusCode: http.StatusForbidden, Code: "step_up_session_only", Message: "needs a token that belongs to a user"})
	if !strings.Contains(err.Error(), "this token has no owner") {
		t.Fatalf("hint missing: %v", err)
	}
}

func TestDeployApprovalPrintsComposeChange(t *testing.T) {
	held := deployApprovalResource{ID: "a1", ComposePath: "docker/compose.yml", Profiles: []string{}, DeployedProfiles: []string{"jobs"}}
	var get, list bytes.Buffer
	printDeployApprovalHuman(&get, held)
	printDeployApprovalsTable(&list, []deployApprovalResource{held, {ID: "a2"}})
	if !strings.Contains(get.String(), "compose file:  docker/compose.yml\nprofiles:      jobs -> none\n") {
		t.Errorf("get = %q", get.String())
	}
	if !strings.Contains(list.String(), "docker/compose.yml, profiles jobs -> none") {
		t.Errorf("list = %q", list.String())
	}
}
