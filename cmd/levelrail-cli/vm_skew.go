package main

import (
	"strings"

	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// vmServerBehind reports a server release older than the CLI release, patch included.
func vmServerBehind(cli, server string) bool {
	// ref: acb52a1f42e9
	c, ok1 := parseSkewVersion(cli)
	s, ok2 := parseSkewVersion(server)
	switch {
	case !ok1 || !ok2:
		return false
	case c.major != s.major:
		return c.major > s.major
	case c.minor != s.minor:
		return c.minor > s.minor
	}
	return c.patch > s.patch
}

// noteServerVersion records what was just installed. Only a verified release has a known version:
// one fetched now, or the one init fetched and tagged. Any other binary clears the record.
func (e *vmEnv) noteServerVersion(bin string, fetched bool) error {
	if bin == "" {
		return nil
	}
	ver := ""
	if fetched {
		ver, _ = releaseTag()
	} else {
		ver = e.keptTag(bin)
	}
	return e.setServerVersion(ver)
}

// keptTag is the release stored with the kept binary, only for that same content.
func (e *vmEnv) keptTag(bin string) string {
	s, err := e.load()
	if err != nil || s.Setup == nil || s.Setup.ControlPlaneTag == "" {
		return ""
	}
	if sum, err := fileSHA256(bin); err != nil || sum != s.Setup.ControlPlaneSHA {
		return ""
	}
	return s.Setup.ControlPlaneTag
}

func (e *vmEnv) setServerVersion(ver string) error {
	return e.updateSettings(func(cur *vmruntime.Settings) { cur.ServerVersion = ver })
}

// upgradeAdvice is the next step when the server in the VM is older than this CLI, or "".
func upgradeAdvice(s vmruntime.Settings) string {
	// A development build has no release for `vm upgrade` to fetch.
	cli, released := releaseTag()
	if !released {
		return ""
	}
	server := s.ServerVersion
	if server == "" {
		// Older installs never recorded it; use what an earlier request saw.
		if dir, err := configDir(cliProg); err == nil {
			server = cliupdate.ServerVersionFor(dir, strings.TrimRight(vmruntime.DashboardURL(s.DashboardPort), "/"))
		}
	}
	if !vmServerBehind(cli, server) {
		return ""
	}
	return "`" + cliProg + " vm upgrade`"
}

// isLocalVMURL reports whether url is the dashboard of the VM on this computer. It only reads files.
func isLocalVMURL(url string) bool {
	path, err := vmSettingsPath()
	if err != nil {
		return false
	}
	s, err := vmruntime.Load(path)
	return err == nil && url == strings.TrimRight(vmruntime.DashboardURL(s.DashboardPort), "/")
}
