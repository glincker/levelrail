package macosrt

import (
	"os"
	"path/filepath"
	"strings"
)

// ReadinessDeps are the probes for what keeps a Mac server running after a power cut.
type ReadinessDeps struct {
	GOOS string
	// Output runs a read only command and returns its output.
	Output func(name string, args ...string) (string, error)
	Exists func(path string) bool
	Home   string
}

// Readiness reports FileVault, restart, sleep, login and launchd settings. It changes nothing.
func Readiness(d ReadinessDeps) []Result {
	// ref: 49315315e104
	if d.GOOS != "darwin" {
		return []Result{{Code: "macos_host", Name: "macOS host", Status: StatusWarn,
			Message: "this host is not macOS, the checks do not apply"}}
	}
	power, err := d.Output("pmset", "-g")
	return []Result{
		fileVaultCheck(d),
		pmsetCheck(power, err, "macos_autorestart", "Restart after power failure", "autorestart", "1", "sudo pmset -a autorestart 1"),
		pmsetCheck(power, err, "macos_sleep", "System sleep", "sleep", "0", "sudo pmset -a sleep 0"),
		autoLoginCheck(d),
		unitCheck(d),
	}
}

func fileVaultCheck(d ReadinessDeps) Result {
	r := Result{Code: "macos_filevault", Name: "FileVault"}
	out, err := d.Output("fdesetup", "status")
	switch {
	case err != nil:
		r.Status, r.Message = StatusUnknown, "could not read the FileVault status"
	case strings.Contains(out, "FileVault is On"):
		r.Status = StatusWarn
		r.Message = "FileVault is on, so after a power cut the Mac waits at the unlock screen until someone types a password"
		r.Fix = "decide between disk encryption and unattended restart; to turn it off: sudo fdesetup disable"
	default:
		r.Status, r.Message = StatusOK, "off"
	}
	return r
}

// pmsetValue reads one setting from "pmset -g" output; lines look like " sleep 1 (sleep prevented by ...)".
func pmsetValue(out, key string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == key {
			return f[1], true
		}
	}
	return "", false
}

func pmsetCheck(out string, err error, code, name, key, want, fix string) Result {
	r := Result{Code: code, Name: name}
	got, ok := pmsetValue(out, key)
	switch {
	case err != nil || !ok:
		r.Status, r.Message = StatusUnknown, "pmset does not report "+key
	case got == want:
		r.Status, r.Message = StatusOK, key+" "+got
	default:
		r.Status, r.Message, r.Fix = StatusWarn, key+" is "+got+", a server wants "+want, fix
	}
	return r
}

func autoLoginCheck(d ReadinessDeps) Result {
	r := Result{Code: "macos_autologin", Name: "Automatic login"}
	out, err := d.Output("defaults", "read", "/Library/Preferences/com.apple.loginwindow", "autoLoginUser")
	if err != nil || strings.TrimSpace(out) == "" {
		r.Status = StatusWarn
		r.Message = "no automatic login, so per user services start only after someone signs in"
		r.Fix = "System Settings, Users & Groups, Automatically log in as (needs FileVault off)"
		return r
	}
	r.Status, r.Message = StatusOK, "on"
	return r
}

func unitCheck(d ReadinessDeps) Result {
	r := Result{Code: "macos_launchd", Name: "Starts with the Mac"}
	plist := Label(RoleControlPlane) + ".plist"
	agent := Label(RoleAgent) + ".plist"
	for _, dir := range []string{filepath.Join(d.Home, "Library", "LaunchAgents"), filepath.Join(string(os.PathSeparator), "Library", "LaunchDaemons")} {
		if d.Exists(filepath.Join(dir, plist)) || d.Exists(filepath.Join(dir, agent)) {
			r.Status, r.Message = StatusOK, "a launchd unit is installed"
			return r
		}
	}
	r.Status, r.Message, r.Fix = StatusWarn, "no launchd unit is installed, nothing restarts the server", "run the launchd install command of the CLI"
	return r
}
