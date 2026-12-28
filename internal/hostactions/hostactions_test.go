package hostactions

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/hostdiag"
)

type fakeHost struct {
	files   map[string]string
	runs    []string
	failOn  string
	timer   bool
	unavail string
	// sshd adds lines to the effective configuration; logins is what the journal holds.
	sshd, logins string
	// badMode lists key files with an owner or mode sshd rejects.
	badMode string
	unit    string
	swarm   string
	// deaf makes dockerd ignore the reload.
	deaf  bool
	onRun func(line string)
}

const (
	keyLogin   = "Accepted publickey for root from 10.0.0.2 port 50000 ssh2: ED25519 SHA256:x\n"
	dockerProc = "/proc/77/cmdline"
)

func newFake() *fakeHost {
	return &fakeHost{files: map[string]string{dockerProc: "/usr/bin/dockerd\x00-H\x00fd://\x00"},
		unit: "{ path=/usr/bin/dockerd ; argv[]=/usr/bin/dockerd -H fd:// $DOCKER_OPTS ; }", swarm: "inactive"}
}

func (f *fakeHost) Run(_ context.Context, bin string, args ...string) (string, error) {
	line := bin + " " + strings.Join(args, " ")
	f.runs = append(f.runs, line)
	if f.failOn != "" && strings.Contains(line, f.failOn) {
		return "", errors.New("boom")
	}
	if f.onRun != nil {
		f.onRun(line)
	}
	switch {
	case bin == binJournalctl:
		return f.logins, nil
	case strings.Contains(line, "--property=ExecStart"):
		return f.unit, nil
	case strings.Contains(line, "--property=MainPID"):
		return "77\n", nil
	case bin == binSystemdRun:
		f.timer = true
	case strings.HasPrefix(line, binSystemctl+" stop "+rollbackUnit):
		f.timer = false
	case strings.HasPrefix(line, binSystemctl+" is-active "+rollbackUnit):
		if f.timer {
			return "active\n", nil
		}
		return "inactive\n", errors.New("inactive")
	case line == binSSHD+" -T":
		out := f.sshd + "pubkeyauthentication yes\nauthorizedkeysfile .ssh/authorized_keys\nauthenticationmethods any\n"
		if _, ok := f.files[SSHDropIn]; ok {
			out += "passwordauthentication no\nkbdinteractiveauthentication no\npermitrootlogin without-password\n"
		} else if !strings.Contains(f.sshd, "permitrootlogin") {
			out += "permitrootlogin yes\n"
		}
		return out, nil
	}
	return "", nil
}

func (f *fakeHost) Read(p string) ([]byte, error) {
	v, ok := f.files[p]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(v), nil
}

func (f *fakeHost) Write(p string, d []byte, _ fs.FileMode) error { f.files[p] = string(d); return nil }
func (f *fakeHost) WriteLike(p string, d []byte, _ string) error {
	f.files[p] = string(d)
	return nil
}
func (f *fakeHost) Rename(from, to string) error {
	f.files[to] = f.files[from]
	delete(f.files, from)
	return nil
}
func (f *fakeHost) Remove(p string) error { delete(f.files, p); return nil }
func (f *fakeHost) Unavailable() string   { return f.unavail }
func (f *fakeHost) DockerInfo(context.Context) (string, bool, error) {
	if f.failOn == "DockerInfo" {
		return "", false, errors.New("boom")
	}
	return f.swarm, !f.deaf && strings.Contains(f.files[daemonFile], `"live-restore": true`), nil
}
func (f *fakeHost) KeyFileTrusted(p string, _ int) bool {
	return p != f.badMode
}

func (f *fakeHost) ran(part string) bool {
	return slices.ContainsFunc(f.runs, func(l string) bool { return strings.Contains(l, part) })
}

func failingReport() hostdiag.HardeningReport {
	return hostdiag.HardeningReport{Family: hostdiag.FamilyDebian, DropIn: true, Checks: []hostdiag.HardeningCheck{
		{ID: hostdiag.CheckSSHPassword, Status: hostdiag.HardeningFail},
		{ID: hostdiag.CheckSSHRoot, Status: hostdiag.HardeningFail},
	}}
}

func withKey(f *fakeHost) *fakeHost {
	f.files[passwdFile] = "root:x:0:0:root:/root:/bin/bash\n"
	f.files["/root/.ssh/authorized_keys"] = "ssh-ed25519 AAAA me\n"
	return f
}

// applySSH applies the plan as it is now, the way an operator who just previewed it does.
func applySSH(ctx context.Context, f *fakeHost) error {
	p, err := PlanSSH(ctx, f, failingReport())
	if err != nil {
		return err
	}
	_, err = ApplySSH(ctx, f, failingReport(), p.PlanHash)
	return err
}

func applyDocker(ctx context.Context, f *fakeHost, c DockerChange) (DockerPlan, error) {
	p, err := PlanDocker(ctx, f, c)
	if err != nil {
		return p, err
	}
	return ApplyDocker(ctx, f, c, p.PlanHash)
}

func TestApplySSHRefusesWithoutKey(t *testing.T) {
	f := newFake()
	f.files[passwdFile] = "root:x:0:0:root:/root:/bin/bash\n"
	if err := applySSH(context.Background(), f); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := f.files[SSHDropIn]; ok || f.timer {
		t.Fatal("nothing may change")
	}
}

func TestApplySSHArmsUndoThenConfirms(t *testing.T) {
	f := withKey(newFake())
	ctx := context.Background()
	if err := applySSH(ctx, f); err != nil {
		t.Fatal(err)
	}
	if !f.timer || f.files[SSHDropIn] == "" || f.files[SSHPendingMarker] == "" {
		t.Fatalf("timer=%v files=%v", f.timer, f.files)
	}
	if !f.ran("enable "+bootUndoUnit) || !strings.Contains(f.files[bootUndoFile], "ConditionPathExists="+SSHPendingMarker) {
		t.Fatalf("no undo for a restart: %v", f.runs)
	}
	if err := ConfirmSSH(ctx, f); !errors.Is(err, ErrRefused) || f.files[SSHDropIn] == "" || !f.timer {
		t.Fatalf("kept without a new login: err=%v timer=%v", err, f.timer)
	}
	f.logins = keyLogin
	if err := ConfirmSSH(ctx, f); err != nil {
		t.Fatal(err)
	}
	if f.files[bootUndoFile] != "" {
		t.Fatal("the restart undo must go once the change is kept")
	}
	if f.timer || f.files[SSHPendingMarker] != "" || f.files[SSHDropIn] == "" {
		t.Fatalf("after confirm: %v", f.files)
	}
}

func TestSSHUndoOnBadReloadAndLostTimer(t *testing.T) {
	ctx := context.Background()
	f := withKey(newFake())
	f.failOn = "sshd -t"
	if err := applySSH(ctx, f); err == nil {
		t.Fatal("want error")
	}
	if _, ok := f.files[SSHDropIn]; ok {
		t.Fatal("drop-in must be removed")
	}

	f = withKey(newFake())
	if err := applySSH(ctx, f); err != nil {
		t.Fatal(err)
	}
	f.timer = false
	st, err := StatusSSH(ctx, f)
	if err != nil || st.Applied || st.Pending {
		t.Fatalf("st=%+v err=%v", st, err)
	}
}

func TestPlanPower(t *testing.T) {
	f := newFake()
	p, err := PlanPower(f, PowerReboot, 2)
	if err != nil || p.Command != "shutdown -r +2" {
		t.Fatalf("p=%+v err=%v", p, err)
	}
	for _, bad := range []struct {
		action string
		delay  int
	}{{"halt", 1}, {PowerReboot, 0}, {PowerShutdown, MaxDelayMinutes + 1}} {
		if _, err := PlanPower(f, bad.action, bad.delay); !errors.Is(err, ErrRefused) {
			t.Errorf("%v: err = %v", bad, err)
		}
	}
	f.files[SSHPendingMarker] = "ssh\n"
	if _, err := PlanPower(f, PowerReboot, 1); !errors.Is(err, ErrRefused) {
		t.Errorf("pending ssh: err = %v", err)
	}
	f.unavail = "in a container"
	if _, err := PlanPower(f, PowerReboot, 1); !errors.Is(err, ErrRefused) {
		t.Errorf("unavailable: err = %v", err)
	}
}

func TestApplyDockerMergesAndRestores(t *testing.T) {
	ctx := context.Background()
	on := true
	f := newFake()
	f.files[daemonFile] = `{"log-driver":"local"}`
	p, err := applyDocker(ctx, f, DockerChange{LiveRestore: &on, Nofile: 65536})
	if err != nil || !p.RestartNeeded {
		t.Fatalf("p=%+v err=%v", p, err)
	}
	for _, want := range []string{`"log-driver": "local"`, `"live-restore": true`, `"nofile"`} {
		if !strings.Contains(f.files[daemonFile], want) {
			t.Errorf("missing %s in %s", want, f.files[daemonFile])
		}
	}
	if err := RevertDocker(ctx, f); err != nil || f.files[daemonFile] != `{"log-driver":"local"}` {
		t.Fatalf("revert: %v %s", err, f.files[daemonFile])
	}

	f.failOn = "--validate"
	if _, err := applyDocker(ctx, f, DockerChange{LiveRestore: &on}); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v", err)
	}
	if f.files[daemonFile] != `{"log-driver":"local"}` {
		t.Fatalf("file changed: %s", f.files[daemonFile])
	}

	f.failOn = ""
	f.files[daemonFile] = "not json"
	if _, err := PlanDocker(ctx, f, DockerChange{LiveRestore: &on}); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v", err)
	}
}

func TestSSHStatusDuringApplyKeepsTheUndo(t *testing.T) {
	ctx := context.Background()
	f := withKey(newFake())
	done := make(chan error, 1)
	// A second tab reads the status right after the timer was armed.
	f.onRun = func(line string) {
		if strings.HasPrefix(line, binSystemdRun) {
			go func() {
				_, err := StatusSSH(ctx, f)
				done <- err
			}()
			time.Sleep(20 * time.Millisecond)
		}
	}
	if err := applySSH(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !f.timer || f.files[SSHDropIn] == "" || f.files[SSHPendingMarker] == "" {
		t.Fatalf("timer=%v files=%v", f.timer, f.files)
	}
	f.onRun = nil
	if err := applySSH(ctx, f); !errors.Is(err, ErrRefused) {
		t.Fatalf("second apply: %v", err)
	}
	if !f.timer || f.files[SSHPendingMarker] == "" {
		t.Fatal("a refused second apply dropped the first undo")
	}
}

func TestApplySSHUndoesWhenAnUndoPathIsMissing(t *testing.T) {
	for _, failOn := range []string{"enable " + bootUndoUnit, binSystemdRun, "is-active " + rollbackUnit} {
		f := withKey(newFake())
		f.failOn = failOn
		if err := applySSH(context.Background(), f); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: err = %v", failOn, err)
		}
		if f.files[SSHDropIn] != "" || f.files[SSHPendingMarker] != "" {
			t.Errorf("%s: left behind %v", failOn, f.files)
		}
	}
}

func TestWatchSSHUndoesAfterRestart(t *testing.T) {
	f := withKey(newFake())
	if err := applySSH(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	f.timer = false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	WatchSSH(ctx, f, func(err error) { t.Error(err) })
	if f.files[SSHDropIn] != "" || SSHPending(f) {
		t.Fatalf("files = %v", f.files)
	}
}

func TestPlanSSHCountsOnlyAccountsSSHLetsIn(t *testing.T) {
	const key = "/root/.ssh/authorized_keys"
	for name, set := range map[string]func(*fakeHost){
		"root login off":     func(f *fakeHost) { f.sshd = "permitrootlogin no\n" },
		"not in AllowUsers":  func(f *fakeHost) { f.sshd = "allowusers alice\nallowusers bob\n" },
		"DenyUsers pattern":  func(f *fakeHost) { f.sshd = "denyusers ro*@10.0.0.1\n" },
		"AllowGroups":        func(f *fakeHost) { f.sshd = "allowgroups ssh\n" },
		"key file mode":      func(f *fakeHost) { f.badMode = key },
		"logins not logged":  func(f *fakeHost) { f.sshd = "loglevel QUIET\n" },
		"restart is planned": func(f *fakeHost) { f.files[scheduledFile] = "USEC=1700000000000000\nMODE=reboot\n" },
	} {
		f := withKey(newFake())
		set(f)
		if p, err := PlanSSH(context.Background(), f, failingReport()); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: plan %+v err %v", name, p, err)
		}
	}
	f := withKey(newFake())
	f.sshd = "allowusers alice\nallowusers root\n"
	if _, err := PlanSSH(context.Background(), f, failingReport()); err != nil {
		t.Errorf("listed account: %v", err)
	}
}

func TestConfirmSSHIgnoresOtherLogins(t *testing.T) {
	ctx := context.Background()
	f := withKey(newFake())
	if err := applySSH(ctx, f); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"Accepted password for root from 10.0.0.2 port 1 ssh2\n",
		"Accepted publickey for rootless from 10.0.0.2 port 1 ssh2\n",
		"Invalid user Accepted publickey for root from 10.0.0.2\n",
	} {
		f.logins = line
		if err := ConfirmSSH(ctx, f); !errors.Is(err, ErrRefused) {
			t.Errorf("%q was taken as proof: %v", line, err)
		}
	}
}

func TestDockerRefusesWhatWouldStopItStarting(t *testing.T) {
	ctx := context.Background()
	on := true
	for name, set := range map[string]func(*fakeHost){
		"unit flag":        func(f *fakeHost) { f.unit = "argv[]=/usr/bin/dockerd --live-restore" },
		"environment flag": func(f *fakeHost) { f.files[dockerProc] = "/usr/bin/dockerd\x00--default-ulimit\x00nofile=1:1" },
		"process unread":   func(f *fakeHost) { delete(f.files, dockerProc) },
		"swarm":            func(f *fakeHost) { f.swarm = "active" },
		"swarm unknown":    func(f *fakeHost) { f.failOn = "DockerInfo" },
	} {
		f := newFake()
		set(f)
		if _, err := applyDocker(ctx, f, DockerChange{LiveRestore: &on}); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: err = %v", name, err)
		}
		if f.files[daemonFile] != "" {
			t.Errorf("%s: file written", name)
		}
	}
}

func TestDockerRestoresWhenTheDaemonIgnoresTheReload(t *testing.T) {
	old := reloadCheckEvery
	reloadCheckEvery = 0
	t.Cleanup(func() { reloadCheckEvery = old })
	on := true
	f := newFake()
	f.deaf = true
	f.files[daemonFile] = `{"log-driver":"local"}`
	if _, err := applyDocker(context.Background(), f, DockerChange{LiveRestore: &on}); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v", err)
	}
	if f.files[daemonFile] != `{"log-driver":"local"}` {
		t.Fatalf("file = %s", f.files[daemonFile])
	}
}

func TestRollbackSSHAfterKeepNeedsProof(t *testing.T) {
	ctx := context.Background()
	f := withKey(newFake())
	if err := applySSH(ctx, f); err != nil {
		t.Fatal(err)
	}
	f.logins = keyLogin
	if err := ConfirmSSH(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := RollbackSSH(ctx, f, false); !errors.Is(err, ErrRefused) || f.files[SSHDropIn] == "" {
		t.Fatalf("a kept change was undone without proof: %v", err)
	}
	own := f.files[SSHDropIn]
	f.files[SSHDropIn] = "PasswordAuthentication no\n"
	if err := RollbackSSH(ctx, f, true); !errors.Is(err, ErrRefused) || f.files[SSHDropIn] == "" {
		t.Fatalf("an operator's own file was removed: %v", err)
	}
	f.files[SSHDropIn] = own
	if err := RollbackSSH(ctx, f, true); err != nil || f.files[SSHDropIn] != "" {
		t.Fatalf("proven undo: %v", err)
	}
}

func TestRevertDockerKeepsLaterEditsAndTheOriginal(t *testing.T) {
	ctx := context.Background()
	on := true
	const original = `{"log-driver":"local"}`
	f := newFake()
	f.files[daemonFile] = original
	if _, err := applyDocker(ctx, f, DockerChange{LiveRestore: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := applyDocker(ctx, f, DockerChange{Nofile: 65536}); err != nil {
		t.Fatal(err)
	}
	wrote := f.files[daemonFile]
	f.files[daemonFile] = `{"live-restore":true,"userns-remap":"default"}`
	if st, err := StatusDocker(f); err != nil || st.CanRevert {
		t.Fatalf("edited file offered for revert: %+v %v", st, err)
	}
	if err := RevertDocker(ctx, f); !errors.Is(err, ErrRefused) || !strings.Contains(f.files[daemonFile], "userns-remap") {
		t.Fatalf("later edit lost: %v %s", err, f.files[daemonFile])
	}
	f.files[daemonFile] = wrote
	if err := RevertDocker(ctx, f); err != nil || f.files[daemonFile] != original {
		t.Fatalf("revert after two changes: %v %s", err, f.files[daemonFile])
	}
	// A backup from a version that kept no hash cannot be proven to be safe.
	f.files[daemonBackup] = original
	if err := RevertDocker(ctx, f); !errors.Is(err, ErrRefused) {
		t.Fatalf("backup without a hash: %v", err)
	}
}

func TestDockerPlanHidesOtherValues(t *testing.T) {
	on := true
	f := newFake()
	f.files[daemonFile] = `{"proxies":{"https-proxy":"http://u:hunter2@proxy"},"log-opts":{"splunk-token":"hunter2"}}`
	p, err := PlanDocker(context.Background(), f, DockerChange{LiveRestore: &on})
	if err != nil {
		t.Fatal(err)
	}
	st, err := StatusDocker(f)
	if err != nil {
		t.Fatal(err)
	}
	if all := p.Before + p.After + st.Config; strings.Contains(all, "hunter2") || !strings.Contains(all, "proxies") {
		t.Fatalf("shown: %s", all)
	}
	if _, err := ApplyDocker(context.Background(), f, DockerChange{LiveRestore: &on}, p.PlanHash); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.files[daemonFile], "hunter2") {
		t.Fatal("the written file must keep the real values")
	}
}

func TestApplyNeedsTheReviewedPlan(t *testing.T) {
	ctx := context.Background()
	on := true
	f := withKey(newFake())
	docker, err := PlanDocker(ctx, f, DockerChange{LiveRestore: &on})
	if err != nil {
		t.Fatal(err)
	}
	ssh, err := PlanSSH(ctx, f, failingReport())
	if err != nil {
		t.Fatal(err)
	}
	f.files[daemonFile] = `{"icc":false}`
	f.files[passwdFile] += "eve:x:1001:1001::/home/eve:/bin/bash\n"
	f.files["/home/eve/.ssh/authorized_keys"] = "ssh-ed25519 AAAA eve\n"
	for _, hash := range []string{"", docker.PlanHash} {
		if _, err := ApplyDocker(ctx, f, DockerChange{LiveRestore: &on}, hash); !errors.Is(err, ErrRefused) {
			t.Errorf("docker hash %q: %v", hash, err)
		}
	}
	for _, hash := range []string{"", ssh.PlanHash} {
		if _, err := ApplySSH(ctx, f, failingReport(), hash); !errors.Is(err, ErrRefused) {
			t.Errorf("ssh hash %q: %v", hash, err)
		}
	}
	if f.files[daemonFile] != `{"icc":false}` || f.files[SSHDropIn] != "" {
		t.Fatalf("changed: %v", f.files)
	}
}

func TestWriteLikeKeepsAPrivateMode(t *testing.T) {
	dir := t.TempDir()
	like, out := filepath.Join(dir, "daemon.json"), filepath.Join(dir, "new")
	if err := os.WriteFile(like, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A leftover candidate from an earlier version is readable by everyone.
	if err := os.WriteFile(out, []byte("old"), 0o644); err != nil { //nolint:gosec // the open mode is what the test starts from
		t.Fatal(err)
	}
	if err := (System{}).WriteLike(out, []byte("new"), like); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}
}
