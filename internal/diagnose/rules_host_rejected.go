package diagnose

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// CauseHostRejected is a web framework refusing the domain it is served on.
const CauseHostRejected = "HOST_NOT_ALLOWED"

// Vite reads this variable as extra allowed hosts, so it is the only one-click case.
const viteAllowedHostsEnv = "__VITE_ADDITIONAL_SERVER_ALLOWED_HOSTS"

var hostRejectedRes = []struct {
	re        *regexp.Regexp
	framework string
}{
	{regexp.MustCompile(`Blocked request\. This host \(\\?"([^"\\]+)\\?"\) is not allowed`), "vite"},
	{regexp.MustCompile(`You may need to add u?'([^']+)' to ALLOWED_HOSTS`), "django"},
	{regexp.MustCompile(`HostAuthorization.*Blocked hosts?: ([A-Za-z0-9.:_-]+)`), "rails"},
}

// A dotted name only, so a wildcard or a pattern is never proposed.
var rejectedHostRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+$`)

var djangoHostsEnvNames = []string{"DJANGO_ALLOWED_HOSTS", "ALLOWED_HOSTS"}

func ruleHostRejected(in Input, lines []line) *Cause {
	// ref: 232fb60ee7ce
	if in.Facts.BuildFailed {
		return nil
	}
	for _, l := range lines {
		for _, d := range hostRejectedRes {
			m := d.re.FindStringSubmatch(l.text)
			if m == nil {
				continue
			}
			host, _, _ := strings.Cut(m[1], ":")
			if !rejectedHostRe.MatchString(host) {
				continue
			}
			return &Cause{
				Code:        CauseHostRejected,
				Title:       "This host is not allowed",
				Explanation: fmt.Sprintf("The app received a request for %s and refused it because that name is not in its list of allowed hosts.", host),
				Confidence:  ConfidenceHigh,
				Evidence:    []Signal{evidence(l)},
				Fixes:       []Fix{hostRejectedFix(d.framework, host, in.Facts.EnvKeys)},
			}
		}
	}
	return nil
}

func hostRejectedFix(framework, host string, keys []string) Fix {
	f := Fix{Label: "Allow " + host, Kind: FixManual, Redeploy: true}
	switch framework {
	case "vite":
		if slices.Contains(keys, viteAllowedHostsEnv) {
			f.Hint = "Add " + host + " to the comma separated list in " + viteAllowedHostsEnv + "."
			return f
		}
		f.Kind = FixPatch
		f.Changes = []Change{{Field: "env." + viteAllowedHostsEnv, To: host}}
		f.Hint = "Older Vite versions ignore this variable. There, add the name to server.allowedHosts and preview.allowedHosts in vite.config."
	case "django":
		for _, name := range djangoHostsEnvNames {
			if slices.Contains(keys, name) {
				f.Hint = "Add " + host + " to " + name + " on the Environment tab, keeping the names already there."
				return f
			}
		}
		f.Hint = "Add '" + host + "' to ALLOWED_HOSTS in settings.py, then redeploy."
	default:
		f.Hint = `Add config.hosts << "` + host + `" to config/environments/production.rb, then redeploy.`
	}
	return f
}
