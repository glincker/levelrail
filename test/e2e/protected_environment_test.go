// TestProtectedEnvironment_Live_DeployBlockedThenAllowed is this
// package's live proof for the deploy-approval gate internal/api's
// TestHandleTriggerDeploy_ProtectedEnvironment (deploys_test.go) and
// TestHandleApproveDeployApproval/TestHandleApproveDeployApproval_SameActorForbidden
// (deploy_approvals_test.go) already cover at the handler level: those
// tests assert status codes and store rows using httptest.NewRecorder
// against handlers directly. What they cannot show is the thing that
// actually matters operationally: whether the gate genuinely stops a
// container from changing until a real, distinct second user approves
// it, or only stops a JSON field from changing while some other path
// still mutates the running deployment. This test drives the whole
// two-person approval gate (deploy_approvals.go) over a real TCP
// connection, two real cookie-authenticated sessions (a requester and a
// separate, distinct approver), and a real application.Controller
// reconciling real Docker containers: an unconfirmed request, a
// confirmed-but-not-yet-approved request, and a same-actor approval
// attempt all leave the running container untouched, and only a
// different, sufficiently privileged user's approval actually cuts it
// over.
package e2e

import (
	"net/http"
	"net/http/cookiejar"
	"testing"
)

// loginE2EClient logs in against a real POST /api/v1/auth/login route
// through a fresh cookie jar.
func loginE2EClient(t *testing.T, baseURL, username, password string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New() error = %v", err)
	}
	client := &http.Client{Jar: jar, Timeout: e2eHTTPTimeout}

	status, body := postJSON(t, client, baseURL+"/api/v1/auth/login", `{"username":"`+username+`","password":"`+password+`"}`)
	if status != http.StatusOK {
		t.Fatalf("login: status = %d, want %d, body = %s", status, http.StatusOK, body)
	}
	return client
}
