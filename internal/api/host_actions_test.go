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
	dropIn  string
}

func (f *apiFakeHost) Run(_ context.Context, bin string, args ...string) (string, error) {
	f.runs = append(f.runs, bin+" "+strings.Join(args, " "))
	return "", nil
}
func (f *apiFakeHost) Read(path string) ([]byte, error) {
	if f.pending && path == hostactions.SSHPendingMarker {
		return []byte("ssh\n"), nil
	}
	if f.dropIn != "" && path == hostactions.SSHDropIn {
		return []byte(f.dropIn), nil
	}
	return nil, fs.ErrNotExist
}
func (f *apiFakeHost) Write(string, []byte, fs.FileMode) error { return nil }
func (f *apiFakeHost) WriteLike(string, []byte, string) error  { return nil }
func (f *apiFakeHost) Rename(string, string) error             { return nil }
func (f *apiFakeHost) Remove(path string) error {
	if path == hostactions.SSHDropIn {
		f.dropIn = ""
	}
	return nil
}
func (f *apiFakeHost) KeyFileTrusted(string, int) bool { return true }
func (f *apiFakeHost) Unavailable() string             { return "" }
func (f *apiFakeHost) DockerInfo(context.Context) (string, bool, error) {
	return "inactive", false, nil
}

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
	body := `{"password":"` + testAdminPassword + `","action":"manage","app":"`
	stepUp := func(scope string) {
		t.Helper()
		if rec := serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/step-up", body+scope+`"}`)); rec.Code != http.StatusOK {
			t.Fatalf("step-up = %d %s", rec.Code, rec.Body.String())
		}
	}
	stepUp(hostActionsStepUpApp)
	if code := post(`{"action":"reboot","delay_minutes":1,"dry_run":false,"confirm":"REBOOT"}`); code != http.StatusForbidden || len(host.runs) != 0 {
		t.Fatalf("with a proof for disks = %d, runs = %v", code, host.runs)
	}
	stepUp(hostPowerStepUpApp)
	if code := post(`{"action":"reboot","delay_minutes":1,"dry_run":false,"confirm":"REBOOT"}`); code != http.StatusAccepted || len(host.runs) != 1 {
		t.Fatalf("apply = %d, runs = %v", code, host.runs)
	}
	if code := post(`{"action":"reboot","delay_minutes":1,"dry_run":false,"confirm":"REBOOT"}`); code != http.StatusForbidden || len(host.runs) != 1 {
		t.Fatalf("second use of one proof = %d, runs = %v", code, host.runs)
	}
}

func TestHostSSHRollbackNeedsProofOnceKept(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	host := &apiFakeHost{pending: true, dropIn: "# Written by Levelrail.\n"}
	rt.sec.actions = host
	post := func(body string) int {
		return serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/system/host-actions/ssh/rollback", body)).Code
	}
	if code := post(""); code != http.StatusOK || host.dropIn != "" {
		t.Fatalf("undo while pending = %d", code)
	}
	host.pending, host.dropIn = false, "# Written by Levelrail.\n"
	if code := post(`{}`); code != http.StatusBadRequest {
		t.Fatalf("no typed word = %d", code)
	}
	if code := post(`{"confirm":"REVERT"}`); code != http.StatusForbidden || host.dropIn == "" {
		t.Fatalf("no proof = %d", code)
	}
	if code := post(`{"confirm":"REVERT","step_up":{"method":"password","password":"` + testAdminPassword + `"}}`); code != http.StatusOK || host.dropIn != "" {
		t.Fatalf("proven = %d", code)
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
