// Package sshguard watches sshd authentication failures on one Linux host and
// blocks noisy sources in its own nftables table.
package sshguard

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Events is what a log excerpt says about sources.
type Events struct {
	Failures map[netip.Addr][]time.Time
	// Accepted holds the latest successful login per source.
	Accepted map[netip.Addr]time.Time
}

var (
	sshdPrefix = regexp.MustCompile(`sshd(?:-session|-auth)?\[(\d+)\]: (.*)$`)
	// Usernames are attacker text, so every pattern takes the address from the end of the line.
	failedLine  = regexp.MustCompile(`^Failed \S+ for .* from (\S+) port \d+(?: ssh2)?(?::[^"]*)?$`)
	acceptLine  = regexp.MustCompile(`^Accepted \S+ for .* from (\S+) port \d+(?: ssh2)?(?::[^"]*)?$`)
	invalidLine = regexp.MustCompile(`^Invalid user .* from (\S+) port \d+$`)
	preauthLine = regexp.MustCompile(`^(?:Connection closed by|Disconnected from|Disconnecting) (?:invalid|authenticating) user .*?(\S+) port \d+(?:: Too many authentication failures)? \[preauth\]$`)
)

// Parse reads sshd lines in journald short-unix or syslog format. Lines it
// cannot parse are ignored.
func Parse(log string, now time.Time) Events {
	ev := Events{Failures: map[netip.Addr][]time.Time{}, Accepted: map[netip.Addr]time.Time{}}
	type key struct {
		pid  string
		addr netip.Addr
	}
	failed := map[key]bool{}
	soft := map[key]time.Time{}
	for _, line := range strings.Split(log, "\n") {
		line = strings.TrimRight(line, "\r ")
		m := sshdPrefix.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		at, ok := lineTime(line[:m[0]], now)
		if !ok {
			continue
		}
		pid, msg := line[m[2]:m[3]], line[m[4]:m[5]]
		if a, ok := match(failedLine, msg); ok {
			ev.Failures[a] = append(ev.Failures[a], at)
			failed[key{pid, a}] = true
		} else if a, ok := match(acceptLine, msg); ok {
			if at.After(ev.Accepted[a]) {
				ev.Accepted[a] = at
			}
		} else if a, ok := match(invalidLine, msg); ok {
			soft[key{pid, a}] = at
		} else if a, ok := match(preauthLine, msg); ok {
			soft[key{pid, a}] = at
		}
	}
	// A connection with no failed line still counts once.
	for k, at := range soft {
		if !failed[k] {
			ev.Failures[k.addr] = append(ev.Failures[k.addr], at)
		}
	}
	return ev
}

func match(re *regexp.Regexp, msg string) (netip.Addr, bool) {
	m := re.FindStringSubmatch(msg)
	if m == nil {
		return netip.Addr{}, false
	}
	a, err := netip.ParseAddr(m[1])
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap().WithZone(""), true
}

// lineTime reads the timestamp ahead of the process name: unix seconds,
// RFC 3339, or the classic "Jan  2 15:04:05" without a year.
func lineTime(head string, now time.Time) (time.Time, bool) {
	f := strings.Fields(head)
	if len(f) == 0 {
		return time.Time{}, false
	}
	if sec, err := strconv.ParseFloat(f[0], 64); err == nil {
		return time.Unix(int64(sec), 0), true
	}
	if t, err := time.Parse(time.RFC3339Nano, f[0]); err == nil {
		return t, true
	}
	if len(f) < 3 {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("Jan 2 15:04:05", strings.Join(f[:3], " "), now.Location())
	if err != nil {
		return time.Time{}, false
	}
	t = t.AddDate(now.Year(), 0, 0)
	if t.After(now.Add(24 * time.Hour)) {
		t = t.AddDate(-1, 0, 0)
	}
	return t, true
}
