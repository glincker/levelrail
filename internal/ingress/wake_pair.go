package ingress

import (
	"crypto/sha256"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// wakePairs maps a held 307 to the replay that follows it, so both edge
// records share one request id. The id is looked up server side by who
// asked for what; a client-sent X-Request-Id is never trusted for this.
type wakePairs struct {
	mu sync.Mutex
	m  map[[sha256.Size]byte]wakePair
	// size lets the common request skip the lock when nothing is pending.
	size atomic.Int64
}

type wakePair struct {
	id      string
	expires time.Time
	// ambiguous means two held calls shared a key, so neither pairs.
	ambiguous bool
}

var (
	defaultWakePairs = &wakePairs{m: map[[sha256.Size]byte]wakePair{}}
	wakePairWindow   atomic.Int64
	wakePairCap      atomic.Int64
)

// SetWakePairLimits raises how long a held call waits for its replay and how
// many may wait, from the wake hold settings. The limits are process wide, so
// they only grow: one app's short hold must not cut pairing for the others.
// Until set, nothing is paired.
func SetWakePairLimits(window time.Duration, capacity int) {
	// ref: 01c6beffe8a5
	raiseTo(&wakePairWindow, int64(window))
	raiseTo(&wakePairCap, int64(capacity))
}

func raiseTo(v *atomic.Int64, n int64) {
	for {
		cur := v.Load()
		if n <= cur || v.CompareAndSwap(cur, n) {
			return
		}
	}
}

func resetWakePairLimits() {
	wakePairWindow.Store(0)
	wakePairCap.Store(0)
}

func wakePairKey(r *http.Request) ([sha256.Size]byte, bool) {
	a := requestClientAddr(r)
	if !a.IsValid() {
		return [sha256.Size]byte{}, false
	}
	h := sha256.New()
	for _, part := range []string{r.Host, a.String(), r.Method, r.URL.RequestURI()} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	var k [sha256.Size]byte
	copy(k[:], h.Sum(nil))
	return k, true
}

// put remembers the held request's id; at the cap, expired entries go first and a full map drops the pairing.
func (p *wakePairs) put(r *http.Request, id string, now time.Time) {
	window, limit := time.Duration(wakePairWindow.Load()), int(wakePairCap.Load())
	if window <= 0 || limit <= 0 {
		return
	}
	key, ok := wakePairKey(r)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if cur, live := p.m[key]; live && cur.expires.After(now) {
		cur.ambiguous = true
		p.m[key] = cur
		return
	}
	if len(p.m) >= limit {
		for k, v := range p.m {
			if !v.expires.After(now) {
				delete(p.m, k)
			}
		}
		if len(p.m) >= limit {
			p.size.Store(int64(len(p.m)))
			return
		}
	}
	p.m[key] = wakePair{id: id, expires: now.Add(window)}
	p.size.Store(int64(len(p.m)))
}

// take returns the held request's id once, for the replay of the same call.
func (p *wakePairs) take(r *http.Request, now time.Time) (string, bool) {
	if p.size.Load() == 0 {
		return "", false
	}
	key, ok := wakePairKey(r)
	if !ok {
		return "", false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	v, found := p.m[key]
	if !found {
		return "", false
	}
	delete(p.m, key)
	p.size.Store(int64(len(p.m)))
	return v.id, v.expires.After(now) && !v.ambiguous
}
