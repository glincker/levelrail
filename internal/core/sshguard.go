package core

import (
	"net/netip"
	"sort"
	"time"
)

// SSHGuardFacts is what the decider sees about one node's recent sshd failures.
type SSHGuardFacts struct {
	Now         time.Time
	Window      time.Duration
	MaxFailures int
	// MaxBlocks caps the active blocks on the node.
	MaxBlocks int
	// Failures holds failure times per source address.
	Failures map[netip.Addr][]time.Time
	// Unblocked addresses were released by an operator and are not blocked again yet.
	Unblocked []netip.Addr
	Allow     []netip.Prefix
	Blocked   []netip.Addr
}

// SSHGuardVerdict lists addresses to block and blocked addresses to release.
type SSHGuardVerdict struct {
	Block   []netip.Addr
	Release []netip.Addr
}

// sharedAddressSpace is carrier NAT space, also used by overlay networks.
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// SSHGuardExempt reports whether an address may never be blocked.
func SSHGuardExempt(a netip.Addr, allow []netip.Prefix) bool {
	// ref: 1dd0e5263a34
	a = a.Unmap().WithZone("")
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() ||
		a.IsMulticast() || a.IsUnspecified() || sharedAddressSpace.Contains(a) {
		return true
	}
	for _, p := range allow {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// JudgeSSHGuard is the basic built-in rule: enough failures inside the window
// blocks a source, unless it is exempt or the cap is reached.
func JudgeSSHGuard(f SSHGuardFacts) SSHGuardVerdict {
	var v SSHGuardVerdict
	blocked := map[netip.Addr]bool{}
	for _, a := range f.Blocked {
		if SSHGuardExempt(a, f.Allow) {
			v.Release = append(v.Release, a)
			continue
		}
		blocked[a] = true
	}
	if f.MaxFailures < 1 || f.Window <= 0 {
		return v
	}
	unblocked := map[netip.Addr]bool{}
	for _, a := range f.Unblocked {
		unblocked[a] = true
	}
	cutoff := f.Now.Add(-f.Window)
	count := map[netip.Addr]int{}
	for a, times := range f.Failures {
		if blocked[a] || unblocked[a] || SSHGuardExempt(a, f.Allow) {
			continue
		}
		n := 0
		for _, t := range times {
			if t.After(cutoff) {
				n++
			}
		}
		if n >= f.MaxFailures {
			count[a] = n
			v.Block = append(v.Block, a)
		}
	}
	sort.Slice(v.Block, func(i, j int) bool {
		if count[v.Block[i]] != count[v.Block[j]] {
			return count[v.Block[i]] > count[v.Block[j]]
		}
		return v.Block[i].Less(v.Block[j])
	})
	if room := max(f.MaxBlocks-len(blocked), 0); len(v.Block) > room {
		v.Block = v.Block[:room]
	}
	return v
}
