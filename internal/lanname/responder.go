// Package lanname answers for app names under .local on the networks this server is
// attached to (multicast DNS, RFC 6762), so a device finds an app with no DNS server.
package lanname

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// State is what a name does on the network.
type State string

// States of a name.
const (
	StateOff         State = "off"
	StatePending     State = "pending"
	StateUnsupported State = "unsupported"
	StateNoNetwork   State = "no_network"
	StateChecking    State = "checking"
	StateAnswering   State = "answering"
	StateConflict    State = "conflict"
)

type claimed struct {
	state  State
	holder string
}

// responder answers for a set of names on a set of links.
type responder struct {
	listen func(Link) (net.PacketConn, error)
	now    func() time.Time

	mu     sync.Mutex
	links  map[Link]*link
	failed map[Link]error
}

func newResponder(listen func(Link) (net.PacketConn, error)) *responder {
	// ref: 8e745103ecd1
	return &responder{listen: listen, now: time.Now, links: map[Link]*link{}, failed: map[Link]error{}}
}

// apply makes names the full set answered on links. A link that could not be opened is tried again next time.
func (r *responder) apply(links []Link, names []string, retry time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	own := map[netip.Addr]bool{}
	for _, l := range links {
		own[l.Address] = true
	}
	for have, l := range r.links {
		l.mu.Lock()
		dead := l.dead
		l.mu.Unlock()
		if dead || !slices.Contains(links, have) || len(names) == 0 {
			l.close()
			delete(r.links, have)
		}
	}
	clear(r.failed)
	if len(names) == 0 {
		return
	}
	for _, want := range links {
		l := r.links[want]
		if l == nil {
			conn, err := r.listen(want)
			if err != nil {
				r.failed[want] = err
				continue
			}
			l = newLink(want, conn, r.now)
			r.links[want] = l
			go l.run()
			go l.read()
		}
		l.set(names, own, retry)
	}
}

// linkError is the last failure on a link, nil when it works or is not in use.
func (r *responder) linkError(want Link) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l := r.links[want]; l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.err
	}
	return r.failed[want]
}

// names merges the links: a conflict on one network is shown before success on another.
func (r *responder) names() map[string]claimed {
	rank := map[State]int{StateAnswering: 1, StateChecking: 2, StateConflict: 3}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]claimed{}
	for _, l := range r.links {
		l.mu.Lock()
		for name, c := range l.claims {
			if rank[c.state] > rank[out[name].state] {
				out[name] = claimed{state: c.state, holder: c.holder}
			}
		}
		l.mu.Unlock()
	}
	return out
}
