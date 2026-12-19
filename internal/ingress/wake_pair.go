package ingress

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	envWakePairWindow = "APP_WAKE_PAIR_WINDOW"
	envWakePairMax    = "APP_WAKE_PAIR_MAX"
)

// wakePairs maps a held 307 to the replay that follows it, so both edge
// records share one request id. The id is looked up server side by who
// asked for what; a client-sent X-Request-Id is never trusted for this.
type wakePairs struct {
	mu sync.Mutex
	m  map[string]wakePair
}

type wakePair struct {
	id      string
	expires time.Time
}

var defaultWakePairs = &wakePairs{m: map[string]wakePair{}}

func wakePairKey(r *http.Request) (string, bool) {
	a := requestClientAddr(r)
	if !a.IsValid() {
		return "", false
	}
	return r.Host + "|" + a.String() + "|" + r.Method + "|" + r.URL.RequestURI(), true
}

func wakePairWindow() time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(envWakePairWindow)))
	if err != nil || d <= 0 {
		return 2 * time.Minute
	}
	return d
}

func wakePairMax() int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(envWakePairMax)))
	if err != nil || n <= 0 {
		return 4096
	}
	return n
}

// put remembers the held request's id; at the cap, expired entries go first and a full map drops the pairing.
func (p *wakePairs) put(r *http.Request, id string, now time.Time) {
	key, ok := wakePairKey(r)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.m) >= wakePairMax() {
		for k, v := range p.m {
			if !v.expires.After(now) {
				delete(p.m, k)
			}
		}
		if len(p.m) >= wakePairMax() {
			return
		}
	}
	p.m[key] = wakePair{id: id, expires: now.Add(wakePairWindow())}
}

// take returns the held request's id once, for the replay of the same call.
func (p *wakePairs) take(r *http.Request, now time.Time) (string, bool) {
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
	return v.id, v.expires.After(now)
}
