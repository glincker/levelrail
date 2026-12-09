// Package baseimage records which base images a Dockerfile build used and
// checks whether their tags have moved since.
package baseimage

import (
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/buildevent"
)

// maxBases bounds how many distinct base images one build records.
const maxBases = 8

var (
	fromStep = regexp.MustCompile(`^\[[^\]]*\] FROM (\S+)$`)
	metaStep = regexp.MustCompile(`^\[[^\]]*\] load metadata for (\S+)$`)
)

// Base is one base image tag and the digest it resolved to during a build.
type Base struct {
	// Ref is the normalized repository and tag, without a digest.
	Ref    string
	Digest string
}

// Collector reads BuildKit step names off the progress stream, the one place
// every builder placement reports the digest it really used.
type Collector struct {
	mu     sync.Mutex
	used   map[string]string
	pinned map[string]bool
}

// NewCollector returns an empty collector.
func NewCollector() *Collector {
	// ref: 47fa4cda4510
	return &Collector{used: map[string]string{}, pinned: map[string]bool{}}
}

// Wrap returns a progress func that observes events and forwards them to next.
func (c *Collector) Wrap(next func(buildevent.ProgressEvent)) func(buildevent.ProgressEvent) {
	return func(ev buildevent.ProgressEvent) {
		c.observe(ev.Step)
		if next != nil {
			next(ev)
		}
	}
}

func (c *Collector) observe(step string) {
	if m := metaStep.FindStringSubmatch(step); m != nil {
		// A digest in the lookup means the Dockerfile pinned it, so a rebuild cannot move.
		if name, _, ok := strings.Cut(m[1], "@"); ok {
			if ref, ok := tagRef(name); ok {
				c.mu.Lock()
				c.pinned[ref] = true
				c.mu.Unlock()
			}
		}
		return
	}
	m := fromStep.FindStringSubmatch(step)
	if m == nil {
		return
	}
	name, dgst, ok := strings.Cut(m[1], "@")
	if !ok || !strings.HasPrefix(dgst, "sha256:") {
		return
	}
	ref, ok := tagRef(name)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, seen := c.used[ref]; seen || len(c.used) < maxBases {
		c.used[ref] = dgst
	}
}

// Bases returns the movable base images seen, sorted by reference.
func (c *Collector) Bases() []Base {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Base, 0, len(c.used))
	for ref, d := range c.used {
		if !c.pinned[ref] {
			out = append(out, Base{Ref: ref, Digest: d})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out
}

func tagRef(name string) (string, bool) {
	named, err := reference.ParseNormalizedNamed(name)
	if err != nil {
		return "", false
	}
	return reference.TagNameOnly(named).String(), true
}
