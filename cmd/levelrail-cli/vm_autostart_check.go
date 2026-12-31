package main

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/limadist"
)

// plistString is the first <string> after key in our own login item.
func plistString(plist, key string) string {
	// ref: 864c8a4a01ea
	_, rest, ok := strings.Cut(plist, "<key>"+key+"</key>")
	if !ok {
		return ""
	}
	start := strings.Index(rest, "<string>")
	end := strings.Index(rest, "</string>")
	if start < 0 || end < start {
		return ""
	}
	var v string
	if xml.Unmarshal([]byte(rest[start:end+len("</string>")]), &v) != nil { //nolint:gosec // decodes one string of our own login item into a plain string
		return ""
	}
	return v
}

// limaFound is a variable so tests can stand in for a Mac with or without Lima.
var limaFound = func() bool {
	path, err := vmruntime.DefaultPath()
	if err != nil {
		return false
	}
	_, _, err = limadist.Find(filepath.Dir(path), exec.LookPath)
	return err == nil
}

// autostartBroken says which recorded tool is gone, or "" when the login item looks usable or is not ours.
func autostartBroken(plistPath string) string {
	data, err := os.ReadFile(plistPath) //nolint:gosec // our own login item
	if err != nil {
		return ""
	}
	missing := func(p string) bool { _, err := os.Stat(p); return os.IsNotExist(err) }
	if exe := plistString(string(data), "ProgramArguments"); filepath.IsAbs(exe) && missing(exe) {
		return exe
	}
	// A limactl folder is put first on PATH when the login item is written.
	first, _, _ := strings.Cut(plistString(string(data), "PATH"), ":")
	// vm start finds a newer managed Lima by itself, so an old folder alone is no problem.
	if filepath.IsAbs(first) && missing(first) && !limaFound() {
		return filepath.Join(first, "limactl")
	}
	return ""
}

func autostartBrokenLine(gone string) string {
	return fmt.Sprintf("the tool it starts is gone (%s), so the VM will not start at login; run `%s vm autostart on`", gone, cliProg)
}
