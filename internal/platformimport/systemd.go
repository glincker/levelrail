package platformimport

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// appDirs hold hand-deployed programs; distribution services live elsewhere.
var appDirs = []string{"/home/", "/opt/", "/srv/", "/usr/local/", "/var/www/"}

var (
	execArgvRe = regexp.MustCompile(`argv\[\]=(.*?) ; `)
	ssPIDRe    = regexp.MustCompile(`pid=(\d+)`)
)

// ParseUnitList returns the unit names of `systemctl list-units --plain --no-legend`.
func ParseUnitList(raw []byte) []string {
	// ref: 530ce85adea2
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if f := strings.Fields(line); len(f) > 0 && strings.HasSuffix(f[0], ".service") {
			out = append(out, f[0])
		}
	}
	return out
}

// ParseUnit reads `systemctl show` output, ok only for a unit that runs a hand-deployed app.
func ParseUnit(raw []byte) (HostProcess, bool) {
	props := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			props[k] = v
		}
	}
	m := execArgvRe.FindStringSubmatch(props["ExecStart"])
	if m == nil {
		return HostProcess{}, false
	}
	cmd := m[1]
	if !isAppCommand(cmd, props["WorkingDirectory"]) {
		return HostProcess{}, false
	}
	pid, _ := strconv.Atoi(props["MainPID"])
	hp := HostProcess{Name: SanitizeName(strings.TrimSuffix(props["Id"], ".service")), Manager: "systemd",
		Runtime: runtimeOf(cmd), Command: maskCommand(cmd), WorkDir: strings.TrimPrefix(props["WorkingDirectory"], "!"), pid: pid}
	for _, kv := range envAssignments(props["Environment"]) {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "PORT" {
			hp.Port = portValue(v)
		}
		hp.EnvNames = append(hp.EnvNames, k)
	}
	slices.Sort(hp.EnvNames)
	return hp, true
}

// envAssignments splits the Environment property, where values with spaces are quoted.
func envAssignments(s string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case r == ' ' && !quoted:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func isAppCommand(cmd, workDir string) bool {
	under := func(p string) bool {
		return slices.ContainsFunc(appDirs, func(d string) bool { return strings.HasPrefix(p, d) })
	}
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return false
	}
	if under(f[0]) {
		return true
	}
	// A system interpreter counts only when what it runs is in an app folder.
	return runtimeOf(cmd) != RuntimeBinary && (under(workDir) || slices.ContainsFunc(f[1:], under))
}

// ApplyListenPorts fills ports from `ss -ltnpH`; a port the process listens on beats its PORT variable.
func ApplyListenPorts(procs []HostProcess, raw []byte) {
	byPID := map[int]int{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		port := portValue(f[3][strings.LastIndex(f[3], ":")+1:])
		for _, m := range ssPIDRe.FindAllStringSubmatch(line, -1) {
			pid, err := strconv.Atoi(m[1])
			if err == nil && port > 0 && (byPID[pid] == 0 || port < byPID[pid]) {
				byPID[pid] = port
			}
		}
	}
	for i := range procs {
		if p := byPID[procs[i].pid]; p > 0 {
			procs[i].Port = p
		}
	}
}
