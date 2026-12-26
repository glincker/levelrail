package hostpatch

import (
	"regexp"
	"strings"
)

var (
	aptRemvLine = regexp.MustCompile(`^Remv (\S+)`)
	rpmArches   = map[string]bool{"x86_64": true, "aarch64": true, "noarch": true, "i686": true, "armv7hl": true, "ppc64le": true, "s390x": true}
)

// InstallSimArgv is the exact install argv in dry-run form, so the simulation resolves what the install would.
func InstallSimArgv(manager string, install []string) []string {
	// ref: 37418625e4ba
	if manager == ManagerAPT {
		return append([]string{install[0], "-s"}, install[1:]...)
	}
	out := []string{install[0], "--assumeno"}
	for _, a := range install[1:] {
		if a != "-y" && a != "-q" {
			out = append(out, a)
		}
	}
	return out
}

// SimulationExtras lists what the install would change beyond the plan; ok is false for an invalid simulation.
func SimulationExtras(manager, out string, code int, planned []string) (extras []string, ok bool) {
	want := make(map[string]bool, len(planned))
	for _, n := range planned {
		want[n] = true
	}
	seen := map[string]bool{}
	add := func(label string) {
		if !seen[label] {
			seen[label] = true
			extras = append(extras, label)
		}
	}
	lines := strings.Split(out, "\n")
	if manager == ManagerAPT {
		if code != 0 {
			return nil, false
		}
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if m := aptInstLine.FindStringSubmatch(line); m != nil && !want[m[1]] && PackageName.MatchString(m[1]) {
				add(m[1])
			} else if m := aptRemvLine.FindStringSubmatch(line); m != nil && PackageName.MatchString(m[1]) {
				add(m[1] + " (remove)")
			}
		}
		return extras, true
	}
	// dnf and yum exit 1 on --assumeno; only their own abort message marks that as a clean dry run.
	aborted := strings.Contains(out, "Operation aborted") || (manager == ManagerYUM && strings.Contains(out, "Exiting on user command"))
	if code != 0 && (code != 1 || !aborted) {
		return nil, false
	}
	section, pending := "", ""
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" || strings.Trim(t, "=") == "" {
			continue
		}
		if strings.HasPrefix(t, "Transaction Summary") {
			break
		}
		if strings.HasSuffix(t, ":") && pending == "" {
			section = t
			continue
		}
		if section == "" {
			continue
		}
		f := strings.Fields(t)
		// Without a TTY dnf wraps a long name onto its own line; the arch starts the next one.
		if pending != "" {
			f, pending = append([]string{pending}, f...), ""
		} else if len(f) == 1 {
			pending = f[0]
			continue
		}
		if f[0] == "replacing" {
			continue
		}
		if len(f) < 4 || !rpmArches[f[1]] || !PackageName.MatchString(f[0]) {
			return nil, false
		}
		name := f[0] + "." + f[1]
		switch {
		case strings.HasPrefix(section, "Removing"), strings.HasPrefix(section, "Erasing"), strings.HasPrefix(section, "Downgrading"):
			add(name + " (" + strings.ToLower(strings.TrimSuffix(section, ":")) + ")")
		case !want[name]:
			add(name)
		}
	}
	if pending != "" {
		return nil, false
	}
	return extras, true
}
