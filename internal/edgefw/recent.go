package edgefw

import (
	"net/netip"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/accesslog"
)

const (
	recentMaxText    = 256
	previewSamples   = 10
	previewMaxShapes = 500
)

type recentRequest struct {
	at      time.Time
	method  string
	host    string
	path    string
	ua      string
	country string
	ip      netip.Addr
	status  int
}

// recentLog is a fixed ring of finished requests that rule previews replay.
// It holds no query string and no header, so those conditions cannot be previewed.
type recentLog struct {
	mu   sync.Mutex
	size int
	buf  []recentRequest
	next int
}

func newRecentLog(size int) *recentLog { return &recentLog{size: size} }

func (l *recentLog) add(req *Request, status int, now time.Time) {
	r := recentRequest{
		at: now, method: clip(req.Method, 16), host: clip(req.Host, 253),
		path: clip(accesslog.RedactSecretPath(req.Path), recentMaxText), ua: clip(req.UserAgent, recentMaxText),
		country: req.Country, ip: req.IP, status: status,
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buf) < l.size {
		l.buf = append(l.buf, r)
		return
	}
	l.buf[l.next] = r
	l.next = (l.next + 1) % l.size
}

func (l *recentLog) snapshot() []recentRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.buf)
}

// PreviewSample is one group of matching requests with the same shape.
type PreviewSample struct {
	Method string `json:"method"`
	Host   string `json:"host"`
	Path   string `json:"path"`
	Count  int    `json:"count"`
}

// Preview is what a rule would have matched among the recent requests.
type Preview struct {
	Scanned int `json:"scanned"`
	Matched int `json:"matched"`
	// MatchedOK counts matches the app answered without an error, the best sign of a false positive.
	MatchedOK   int             `json:"matched_ok"`
	Clients     int             `json:"clients"`
	Since       *time.Time      `json:"since,omitempty"`
	Samples     []PreviewSample `json:"samples"`
	Unsupported []Field         `json:"unsupported"`
}

// Finished notes how a request ended, for rule previews and scanner detection.
func (e *Engine) Finished(req *Request, v Verdict, status int, now time.Time) {
	if e.exempt(req) || certValidation(req) {
		return
	}
	e.recent.add(req, status, now)
	e.scan(req, v, status, now)
}

// Preview replays the recent requests against r. Conditions on data the
// ring does not keep are listed in Unsupported and nothing is matched.
func (e *Engine) Preview(r Rule) Preview {
	out := Preview{Samples: []PreviewSample{}, Unsupported: []Field{}}
	items := e.recent.snapshot()
	hasCountry := slices.ContainsFunc(items, func(q recentRequest) bool { return q.country != "" })
	for _, c := range r.Conditions {
		missing := c.Field == FieldHeader || c.Field == FieldQuery || (c.Field == FieldCountry && !hasCountry)
		if missing && !slices.Contains(out.Unsupported, c.Field) {
			out.Unsupported = append(out.Unsupported, c.Field)
		}
	}
	out.Scanned = len(items)
	for i := range items {
		if out.Since == nil || items[i].at.Before(*out.Since) {
			at := items[i].at.UTC()
			out.Since = &at
		}
	}
	if len(out.Unsupported) > 0 {
		return out
	}
	c := compileRule(r)
	apps := e.apps.Load()
	shapes := map[PreviewSample]int{}
	clients := map[netip.Addr]struct{}{}
	for i := range items {
		q := &items[i]
		req := Request{Method: q.method, Host: q.host, Path: q.path, UserAgent: q.ua, IP: q.ip, Country: q.country}
		if !c.inScope(q.host, apps) || !c.matches(&req) {
			continue
		}
		out.Matched++
		if q.status > 0 && q.status < 400 {
			out.MatchedOK++
		}
		clients[q.ip] = struct{}{}
		k := PreviewSample{Method: q.method, Host: q.host, Path: normalizePath(q.path)}
		if _, ok := shapes[k]; ok || len(shapes) < previewMaxShapes {
			shapes[k]++
		}
	}
	out.Clients = len(clients)
	for k, n := range shapes {
		k.Count = n
		out.Samples = append(out.Samples, k)
	}
	sort.Slice(out.Samples, func(i, j int) bool {
		a, b := out.Samples[i], out.Samples[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Host+a.Path+a.Method < b.Host+b.Path+b.Method
	})
	if len(out.Samples) > previewSamples {
		out.Samples = out.Samples[:previewSamples]
	}
	return out
}
