package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/limadist"
)

const (
	vmAutostartLog = vmAutostartLogName
	// launchd starts jobs with this minimal PATH.
	vmLaunchdPath = "/usr/bin:/bin:/usr/sbin:/sbin"
)

// autostartHost is what on needs from this computer; tests replace it.
type autostartHost struct {
	executable func() (string, error)
	lookPath   func(string) (string, error)
	tempRoots  []string
}

func systemAutostartHost() autostartHost {
	// ref: faaadb3af506
	return autostartHost{
		executable: os.Executable,
		lookPath:   exec.LookPath,
		tempRoots:  []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"},
	}
}

func (e *vmEnv) autostartPlist() string {
	return filepath.Join(e.homeDir, "Library", "LaunchAgents", autostartLabel()+".plist")
}

func (e *vmEnv) autostartOn() bool {
	_, err := os.Stat(e.autostartPlist())
	return err == nil
}

// removeAutostart reports whether there was a login item to remove.
func (e *vmEnv) removeAutostart() (bool, error) {
	err := os.Remove(e.autostartPlist())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_ = os.Remove(filepath.Join(e.dataDir, vmAutostartLog))
	return true, nil
}

func (e *vmEnv) autostart(action string, host autostartHost, stdout io.Writer) error {
	switch action {
	case "status":
		state := "off"
		if e.autostartOn() {
			state = "on (" + e.autostartPlist() + ")"
		}
		_, _ = fmt.Fprintf(stdout, "Autostart:  %s\n", state)
		if gone := autostartBroken(e.autostartPlist()); gone != "" {
			_, _ = fmt.Fprintf(stdout, "Problem:    %s\n", autostartBrokenLine(gone))
		}
		return nil
	case "off":
		removed, err := e.removeAutostart()
		if err != nil {
			return err
		}
		msg := "Autostart was not on."
		if removed {
			msg = "Autostart is off. The VM keeps running until you stop it."
		}
		_, _ = fmt.Fprintln(stdout, msg)
		return nil
	}
	if _, err := e.load(); err != nil {
		return fmt.Errorf("%w; run `%s vm init` first", err, cliProg)
	}
	exe, err := stableExecutable(host)
	if err != nil {
		return err
	}
	path := vmLaunchdPath
	if bin, _, ferr := limadist.Find(e.dataDir, host.lookPath); ferr == nil {
		path = filepath.Dir(bin) + ":" + path
	}
	log := filepath.Join(e.dataDir, vmAutostartLog)
	// Created first so launchd does not make it world readable.
	f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, vmFileMode) //nolint:gosec // our data dir
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	plist := e.autostartPlist()
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil { //nolint:gosec // the standard LaunchAgents mode
		return err
	}
	if err := os.WriteFile(plist, renderAutostart(exe, path, log), 0o644); err != nil { //nolint:gosec // launchd reads it, no secrets
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Autostart is on: the VM starts at your next login.\nLogin item: %s\nLog:        %s\n", plist, log)
	return nil
}

// stableExecutable is a CLI path that still exists after an upgrade or a reboot.
func stableExecutable(host autostartHost) (string, error) {
	exe, err := host.executable()
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", exe, err)
	}
	for _, p := range []string{exe, resolved} {
		if strings.Contains(p, "/go-build") || strings.Contains(p, "/AppTranslocation/") {
			return "", fmt.Errorf("%s is a temporary copy; install the CLI and run this again", p)
		}
		for _, root := range host.tempRoots {
			if strings.HasPrefix(p, filepath.Clean(root)+"/") {
				return "", fmt.Errorf("%s is in a temporary folder; install the CLI and run this again", p)
			}
		}
	}
	// A brew Cellar path holds the version and vanishes on upgrade; the prefix bin link stays.
	if prefix, _, ok := strings.Cut(resolved, "/Cellar/"); ok {
		link := filepath.Join(prefix, "bin", filepath.Base(resolved))
		if _, err := os.Stat(link); err != nil {
			return "", fmt.Errorf("%s is not linked into %s/bin; run `brew link` and try again", resolved, prefix)
		}
		return link, nil
	}
	return exe, nil
}

func renderAutostart(exe, path, log string) []byte {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	// No KeepAlive, so `vm stop` stays stopped. The process group is left alone so the VM outlives the job.
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + esc(autostartLabel()) + `</string>
	<key>ProgramArguments</key>
	<array><string>` + esc(exe) + `</string><string>vm</string><string>start</string></array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>` + vmruntime.EnvEnabled + `</key><string>on</string>
		<key>PATH</key><string>` + esc(path) + `</string>
	</dict>
	<key>RunAtLoad</key><true/>
	<key>AbandonProcessGroup</key><true/>
	<key>StandardOutPath</key><string>` + esc(log) + `</string>
	<key>StandardErrorPath</key><string>` + esc(log) + `</string>
</dict>
</plist>
`)
}

// loginItemBroken is autostartBroken for this user's login item.
func loginItemBroken() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return autostartBroken((&vmEnv{homeDir: home}).autostartPlist())
}
