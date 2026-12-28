package api

import (
	"context"
	"io/fs"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/hostactions"
)

type apiFakeHost struct {
	runs    []string
	pending bool
}

func (f *apiFakeHost) Run(_ context.Context, bin string, args ...string) (string, error) {
	f.runs = append(f.runs, bin+" "+strings.Join(args, " "))
	return "", nil
}
func (f *apiFakeHost) Read(path string) ([]byte, error) {
	if f.pending && path == hostactions.SSHPendingMarker {
		return []byte("ssh\n"), nil
	}
	return nil, fs.ErrNotExist
}
func (f *apiFakeHost) Write(string, []byte, fs.FileMode) error { return nil }
func (f *apiFakeHost) Rename(string, string) error             { return nil }
func (f *apiFakeHost) Remove(string) error                     { return nil }
func (f *apiFakeHost) KeyFileTrusted(string, int) bool         { return true }
func (f *apiFakeHost) Unavailable() string                     { return "" }

func TestHostPowerNeedsPlanConfirmAndStepUp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	host := &apiFakeHost{}
	rt.sec.actions = host
	post := func(body string) int {
		return serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/system/host-actions/power", body)).Code
	}

	if code := post(`{"action":"reboot","delay_minutes":1}`); code != http.StatusOK || len(host.runs) != 0 {
		t.Fatalf("dry run = %d, runs = %v", code, host.runs)
	}
	if code := post(`{"action":"reboot","delay_minutes":1,"dry_run":false,"confirm":"yes"}`); code != http.StatusBadRequest {
		t.Fatalf("wrong word = %d", code)
	}
	if code := post(`{"action":"reboot","delay_minutes":1,"dry_run":false,"confirm":"REBOOT"}`); code != http.StatusForbidden || len(host.runs) != 0 {
		t.Fatalf("without step-up = %d, runs = %v", code, host.runs)
	}
	body := `{"password":"` + testAdminPassword + `","action":"manage","app":"` + hostActionsStepUpApp + `"}`
	if rec := serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/step-up", body)); rec.Code != http.StatusOK {
		t.Fatalf("step-up = %d %s", rec.Code, rec.Body.String())
	}
	if code := post(`{"action":"reboot","delay_minutes":1,"dry_run":false,"confirm":"REBOOT"}`); code != http.StatusAccepted || len(host.runs) != 1 {
		t.Fatalf("apply = %d, runs = %v", code, host.runs)
	}
}

func TestPatchRebootWaitsForAPendingSSHChange(t *testing.T) {
	rt, _, fake := patchTestRouter(t)
	host := &apiFakeHost{pending: true}
	rt.sec.actions = host
	run := nodePatchRun{NodeID: "local", RebootIfRequired: true}
	rt.maybeRebootAfterPatch(context.Background(), rt.patcher(), &run)
	if run.RebootScheduled || fake.callContaining(patchBinShutdown) || !strings.Contains(run.RebootNote, "SSH change") {
		t.Fatalf("run = %+v", run)
	}
	host.pending = false
	rt.maybeRebootAfterPatch(context.Background(), rt.patcher(), &run)
	if !run.RebootScheduled {
		t.Fatalf("run = %+v", run)
	}
}

func TestDiskGrowAndGPUSetupNeedStepUp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	for path, body := range map[string]string{
		"/api/v1/nodes/local/disk/grow": `{"confirm":"GROW"}`,
		"/api/v1/nodes/local/gpu-setup": `{"confirm":true}`,
	} {
		rec := serveMobile(rt, authedRequest(t, cookie, http.MethodPost, path, body))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errCodeStepUpRequired) {
			t.Errorf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
}
