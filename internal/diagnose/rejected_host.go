package diagnose

import (
	"slices"
	"strings"
)

// RejectedHost reads the framework and the refused host name from a log line.
// Anyone who can reach the app chooses that name, so only one of own is returned.
func RejectedHost(text string, own []string) (framework, host string, ok bool) {
	// ref: a851cda8c0f5
	for _, d := range hostRejectedRes {
		for _, m := range d.re.FindAllStringSubmatch(text, -1) {
			if h, named := rejectedName(m[1]); named && ownHost(h, own) {
				return d.framework, h, true
			}
		}
	}
	return "", "", false
}

// OnlyOwnRejectedHosts drops every line that says the app refused a name it is not served on, so
// a forged Host header is never proposed and cannot hide the real one.
func OnlyOwnRejectedHosts(in Input, own []string) Input {
	keep := func(text string) string {
		lines := strings.Split(text, "\n")
		return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return refusesForeignHost(l, own) }), "\n")
	}
	if in.Attempt != nil {
		attempt := *in.Attempt
		attempt.Error = keep(attempt.Error)
		in.Attempt = &attempt
	}
	in.Conditions = slices.Clone(in.Conditions)
	for i := range in.Conditions {
		in.Conditions[i].Message = keep(in.Conditions[i].Message)
	}
	logs := make([]string, 0, len(in.RecentLogLines))
	for _, l := range in.RecentLogLines {
		if kept := keep(l); kept != "" || l == "" {
			logs = append(logs, kept)
		}
	}
	in.RecentLogLines = logs
	return in
}

func refusesForeignHost(line string, own []string) bool {
	for _, d := range hostRejectedRes {
		for _, m := range d.re.FindAllStringSubmatch(line, -1) {
			if h, named := rejectedName(m[1]); named && !ownHost(h, own) {
				return true
			}
		}
	}
	return false
}

// rejectedName strips the port. The host is a dotted name, never a wildcard or a pattern.
func rejectedName(raw string) (string, bool) {
	h, _, _ := strings.Cut(raw, ":")
	return h, rejectedHostRe.MatchString(h)
}

func ownHost(host string, own []string) bool {
	return slices.ContainsFunc(own, func(o string) bool { return strings.EqualFold(o, host) })
}
