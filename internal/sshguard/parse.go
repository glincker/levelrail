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

// Usernames and certificate key ids are attacker text. The first "from" must
// be the only reading of the line, or the line is skipped. In auth.log any
// local user can forge a whole sshd line; journald (by unit) does not allow it.
var (
	sshdPrefix  = regexp.MustCompile(`^(\S+ \S+ |[A-Z][a-z]{2} +\d+ [\d:]+ \S+ )sshd(?:-session|-auth)?\[(\d+)\]: (.*)$`)
	failedHead  = regexp.MustCompile(`^Failed \S+ for `)
	acceptHead  = regexp.MustCompile(`^Accepted \S+ for `)
	invalidHead = regexp.MustCompile(`^Invalid user `)
	fromPhrase  = regexp.MustCompile(` from (\S+) port \d+`)
	authTail    = regexp.MustCompile(`^(?: ssh2(?:: .*)?)?$`)
	preauthLine = regexp.MustCompile(`^(?:Connection closed by|Disconnected from|Disconnecting) (?:invalid|authenticating) user .*?(\S+) port \d+(?:: Too many authentication failures)? \[preauth\]$`)
)

// fromAuth reads the source of a Failed or Accepted line.
func fromAuth(head *regexp.Regexp, msg string) (netip.Addr, bool) {
	// ref: 566ff754bf7a
	loc := fromPhrase.FindStringSubmatchIndex(msg)
	if !head.MatchString(msg) || loc == nil {
		return netip.Addr{}, false
	}
	rest := msg[loc[1]:]
	if !authTail.MatchString(rest) || strings.Count(rest, " ssh2") > 1 {
		return netip.Addr{}, false
	}
	return parseSource(msg[loc[2]:loc[3]])
}

func fromInvalid(msg string) (netip.Addr, bool) {
	loc := fromPhrase.FindStringSubmatchIndex(msg)
	if !invalidHead.MatchString(msg) || loc == nil || loc[1] != len(msg) {
		return netip.Addr{}, false
	}
	return parseSource(msg[loc[2]:loc[3]])
}

func fromPreauth(msg string) (netip.Addr, bool) {
	m := preauthLine.FindStringSubmatch(msg)
	if m == nil {
		return netip.Addr{}, false
	}
	return parseSource(m[1])
}

func parseSource(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap().WithZone(""), true
}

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
	// ambiguous holds failed lines with no trustworthy address, per sshd process.
	ambiguous := map[string][]time.Time{}
	for _, line := range strings.Split(log, "\n") {
		line = strings.TrimRight(line, "\r ")
		m := sshdPrefix.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		at, ok := lineTime(line[m[2]:m[3]], now)
		if !ok {
			continue
		}
		pid, msg := line[m[4]:m[5]], line[m[6]:m[7]]
		if a, ok := fromAuth(failedHead, msg); ok {
			ev.Failures[a] = append(ev.Failures[a], at)
			failed[key{pid, a}] = true
		} else if a, ok := fromAuth(acceptHead, msg); ok {
			if at.After(ev.Accepted[a]) {
				ev.Accepted[a] = at
			}
		} else if a, ok := fromInvalid(msg); ok {
			soft[key{pid, a}] = at
		} else if a, ok := fromPreauth(msg); ok {
			// The close line ends with the real address, so it owns those failures.
			if times := ambiguous[pid]; len(times) > 0 {
				ev.Failures[a] = append(ev.Failures[a], times...)
				failed[key{pid, a}] = true
				delete(ambiguous, pid)
			} else {
				soft[key{pid, a}] = at
			}
		} else if failedHead.MatchString(msg) {
			ambiguous[pid] = append(ambiguous[pid], at)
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
