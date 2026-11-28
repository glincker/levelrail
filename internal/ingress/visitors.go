package ingress

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/trafficclass"
)

const (
	defaultVisitorTopN   = 10
	maxVisitorTopN       = 50
	visitorSeriesBuckets = 24
	defaultVisitorSalt   = 24 * time.Hour
	// defaultVisitorSession seeds the session timeout when no setting is wired.
	defaultVisitorSession = 30 * time.Minute
)

// VisitorSummaryOptions selects what Summarize aggregates.
type VisitorSummaryOptions struct {
	Domain string
	Since  time.Time
	Until  time.Time
	TopN   int
}

// CountedItem is one ranked label.
type CountedItem struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// VisitorBucket is one sparkline step.
type VisitorBucket struct {
	Start    time.Time `json:"start"`
	Requests int       `json:"requests"`
	Visitors int       `json:"visitors"`
	// Pages is human page loads only, so the People series ignores bots, assets and probes.
	Pages int `json:"pages"`
}

// DomainVisitors is the per-domain split of a summary.
type DomainVisitors struct {
	Domain   string `json:"domain"`
	Requests int    `json:"requests"`
	Visitors int    `json:"visitors"`
}

// ClassCounts is requests per traffic class; a class a path rule ignores is in none of them.
// Monitor is live only: stored rollups fold probes into Bot.
type ClassCounts struct {
	Page     int `json:"page"`
	API      int `json:"api"`
	Asset    int `json:"asset"`
	Bot      int `json:"bot"`
	Prefetch int `json:"prefetch"`
	Other    int `json:"other"`
	Monitor  int `json:"monitor,omitempty"`
}

// OtherTraffic is everything that is not a human page view, as separate counts.
// Errors is the 4xx and 5xx share of all requests, so it overlaps the other fields.
type OtherTraffic struct {
	Bots     int `json:"bots"`
	Monitors int `json:"monitors"`
	API      int `json:"api"`
	Assets   int `json:"assets"`
	Errors   int `json:"errors"`
}

func (c *ClassCounts) add(class trafficclass.Class, n int) {
	switch class {
	case trafficclass.Page:
		c.Page += n
	case trafficclass.API:
		c.API += n
	case trafficclass.Asset:
		c.Asset += n
	case trafficclass.Bot:
		c.Bot += n
	case trafficclass.Prefetch:
		c.Prefetch += n
	case trafficclass.Other:
		c.Other += n
	case trafficclass.Monitor:
		c.Monitor += n
	}
}

func (c *ClassCounts) merge(o ClassCounts) {
	c.Page += o.Page
	c.API += o.API
	c.Asset += o.Asset
	c.Bot += o.Bot
	c.Prefetch += o.Prefetch
	c.Other += o.Other
	c.Monitor += o.Monitor
}

// pageLabel is the page path as stored: ids collapsed, trailing slash folded, clipped.
func pageLabel(path string) string {
	return truncate(telemetry.NormalizeRoute(path, maxPageDepth), maxPageLabel)
}

const (
	maxPageDepth = 32
	maxPageLabel = 128
)

// VisitorSummary is aggregate only: no address, hash or user agent leaves the process.
//
// Visitors counts humans only (page-class GET page views): the largest distinct count in any one
// salt period inside the window, because a salted hash cannot link a person across periods.
type VisitorSummary struct {
	Requests int `json:"requests"`
	Visitors int `json:"visitors"`
	// Sessions estimates visits: a person's page views split by the session timeout setting.
	Sessions int `json:"sessions"`
	// Other splits non-human traffic into separate counts; additive, older clients ignore it.
	Other    OtherTraffic   `json:"other_traffic"`
	Status   map[string]int `json:"status"`
	TopPaths []CountedItem  `json:"top_paths"`
	// Classes splits Requests by traffic class; TopPages ranks successful page-class GETs only.
	Classes  ClassCounts   `json:"classes"`
	TopPages []CountedItem `json:"top_pages"`
	// PagesOnly is set by the API when the traffic-analytics feature is on, so clients show TopPages as "Top pages".
	PagesOnly  bool             `json:"pages_only"`
	TopRefs    []CountedItem    `json:"top_referrers"`
	Series     []VisitorBucket  `json:"series"`
	Domains    []DomainVisitors `json:"domains"`
	OldestKept time.Time        `json:"oldest_record,omitempty"`
	SaltPeriod string           `json:"salt_period"`

	// periods and domPeriods keep distinct human counts per salt period so stored rollups merge without double counting.
	periods    map[int64]int
	domPeriods map[string]map[int64]int
}

// finish derives Other from the status and class counts once merging is done.
func (s *VisitorSummary) finish() {
	s.Other = OtherTraffic{Bots: s.Classes.Bot, Monitors: s.Classes.Monitor, API: s.Classes.API,
		Assets: s.Classes.Asset, Errors: s.Status["4xx"] + s.Status["5xx"]}
}

// statusBucket maps a status to its 2xx..5xx slot. An accepted upgrade (101) is a successful
// response, so it counts as 2xx.
func statusBucket(status int) (int, bool) {
	if status == http.StatusSwitchingProtocols {
		return 2, true
	}
	c := status / 100
	return c, c >= 2 && c <= 5
}

// isHumanView is the only request that makes a visitor: a successful GET page view.
func isHumanView(class trafficclass.Class, method string, status int) bool {
	return class == trafficclass.Page && trafficclass.IsPageView(method, status)
}

// visitorAddr folds an IPv6 address to its /64 so privacy-extension addresses of one device count once.
func visitorAddr(a netip.Addr) string {
	a = a.Unmap()
	if a.Is6() {
		if p, err := a.Prefix(ipv6FoldBits); err == nil {
			return p.Addr().String()
		}
	}
	return a.String()
}

// ipv6FoldBits is the network prefix of a household or device, the part privacy addresses do not change.
const ipv6FoldBits = 64

// uniques is a set of visitor hashes per salt period.
type uniques map[int64]map[string]struct{}

func (u uniques) add(period int64, h string) {
	set := u[period]
	if set == nil {
		set = map[string]struct{}{}
		u[period] = set
	}
	set[h] = struct{}{}
}

func (u uniques) counts() map[int64]int {
	out := make(map[int64]int, len(u))
	for p, set := range u {
		out[p] = len(set)
	}
	return out
}

// countSessions counts visits in sorted view times: a gap of at least timeout starts a new one.
func countSessions(times []time.Time, timeout time.Duration) int {
	if len(times) == 0 {
		return 0
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	n := 1
	for i := 1; i < len(times); i++ {
		if times[i].Sub(times[i-1]) >= timeout {
			n++
		}
	}
	return n
}

// SetVisitorSessionSource makes the session timeout follow a saved setting.
func (l *AccessLog) SetVisitorSessionSource(fn func() time.Duration) {
	if l != nil {
		l.sessionSrc.Store(&fn)
	}
}

func (l *AccessLog) sessionTimeout() time.Duration {
	if p := l.sessionSrc.Load(); p != nil {
		if d := (*p)(); d > 0 {
			return d
		}
	}
	d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("APP_VISITOR_SESSION_TIMEOUT")))
	if err != nil || d <= 0 {
		return defaultVisitorSession
	}
	return d
}

func peak(m map[int64]int) int {
	best := 0
	for _, n := range m {
		best = max(best, n)
	}
	return best
}

// SetVisitorRotationSource makes the salt period follow a saved setting.
func (l *AccessLog) SetVisitorRotationSource(fn func() time.Duration) {
	if l != nil {
		l.rotationSrc.Store(&fn)
	}
}

func (l *AccessLog) saltPeriod() time.Duration {
	if p := l.rotationSrc.Load(); p != nil {
		if d := (*p)(); d > 0 {
			return d
		}
	}
	d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("APP_VISITOR_SALT_ROTATION")))
	if err != nil || d <= 0 {
		return defaultVisitorSalt
	}
	return d
}

// visitorSecret is random per process and never persisted, so hashes cannot be replayed after a restart.
func (l *AccessLog) visitorSecret() []byte {
	l.secretOnce.Do(func() {
		l.secret = make([]byte, 32)
		_, _ = rand.Read(l.secret)
	})
	return l.secret
}

func (l *AccessLog) visitorHash(ip string, at time.Time, period time.Duration) string {
	m := hmac.New(sha256.New, l.visitorSecret())
	m.Write([]byte(strconv.FormatInt(periodIndex(at, period), 10) + "|"))
	m.Write([]byte(ip))
	return hex.EncodeToString(m.Sum(nil)[:8])
}

func periodIndex(at time.Time, period time.Duration) int64 {
	return at.UnixNano() / int64(period)
}

func visitorTopN(n int) int {
	if n <= 0 {
		if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("APP_VISITOR_TOP_N"))); err == nil && v > 0 {
			n = v
		} else {
			n = defaultVisitorTopN
		}
	}
	if n > maxVisitorTopN {
		n = maxVisitorTopN
	}
	return n
}

func topCounts(m map[string]int, n int) []CountedItem {
	out := make([]CountedItem, 0, len(m))
	for k, v := range m {
		out = append(out, CountedItem{Label: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(h, "."))
}

// Summarize aggregates retained records for keys into visitor counts, status classes,
// top pages and referrers, and a fixed-step series over [Since, Until].
func (l *AccessLog) Summarize(keys []string, o VisitorSummaryOptions) VisitorSummary {
	if l == nil {
		return VisitorSummary{Status: map[string]int{}}
	}
	period := l.saltPeriod()
	sum := VisitorSummary{Status: map[string]int{"2xx": 0, "3xx": 0, "4xx": 0, "5xx": 0}, SaltPeriod: period.String(),
		TopPaths: []CountedItem{}, TopPages: []CountedItem{}, TopRefs: []CountedItem{}, Domains: []DomainVisitors{}}
	if o.Until.IsZero() {
		o.Until = time.Now()
	}
	span := o.Until.Sub(o.Since)
	if span <= 0 {
		return sum
	}
	step := span / visitorSeriesBuckets
	if step <= 0 {
		step = time.Second
	}
	series := make([]VisitorBucket, visitorSeriesBuckets)
	bucketSeen := make([]uniques, visitorSeriesBuckets)
	for i := range series {
		series[i].Start = o.Since.Add(time.Duration(i) * step)
		bucketSeen[i] = uniques{}
	}
	domain := hostOnly(o.Domain)
	seen := uniques{}
	viewTimes := map[string][]time.Time{}
	paths, refs, pages := map[string]int{}, map[string]int{}, map[string]int{}
	labels := map[string]string{}
	type dom struct {
		req  int
		seen uniques
	}
	doms := map[string]*dom{}
	for _, rec := range l.Since(keys, o.Since) {
		if rec.Time.After(o.Until) || rec.Class == trafficclass.Ignored {
			continue
		}
		host := hostOnly(rec.Host)
		if domain != "" && host != domain {
			continue
		}
		if sum.OldestKept.IsZero() || rec.Time.Before(sum.OldestKept) {
			sum.OldestKept = rec.Time
		}
		sum.Requests++
		if c, ok := statusBucket(rec.Status); ok {
			sum.Status[strconv.Itoa(c)+"xx"]++
		}
		paths[rec.Path]++
		sum.Classes.add(rec.Class, 1)
		if rec.Class == trafficclass.Page && trafficclass.IsPageView(rec.Method, rec.Status) {
			lbl, ok := labels[rec.Path]
			if !ok {
				lbl = pageLabel(rec.Path)
				labels[rec.Path] = lbl
			}
			pages[lbl]++
		}
		if rec.Referrer != "" {
			refs[rec.Referrer]++
		}
		d := doms[host]
		if d == nil {
			d = &dom{seen: uniques{}}
			doms[host] = d
		}
		d.req++
		idx := int(rec.Time.Sub(o.Since) / step)
		if idx >= visitorSeriesBuckets {
			idx = visitorSeriesBuckets - 1
		}
		series[idx].Requests++
		if !isHumanView(rec.Class, rec.Method, rec.Status) {
			continue
		}
		series[idx].Pages++
		if rec.Client.IsValid() {
			pi := periodIndex(rec.Time, period)
			h := l.visitorHash(visitorAddr(rec.Client), rec.Time, period)
			seen.add(pi, h)
			d.seen.add(pi, h)
			bucketSeen[idx].add(pi, h)
			viewTimes[h] = append(viewTimes[h], rec.Time)
		}
	}
	timeout := l.sessionTimeout()
	for _, ts := range viewTimes {
		sum.Sessions += countSessions(ts, timeout)
	}
	for i := range series {
		series[i].Visitors = peak(bucketSeen[i].counts())
	}
	sum.periods = seen.counts()
	sum.Visitors = peak(sum.periods)
	sum.domPeriods = map[string]map[int64]int{}
	sum.Series = series
	n := visitorTopN(o.TopN)
	sum.TopPaths, sum.TopRefs, sum.TopPages = topCounts(paths, n), topCounts(refs, n), topCounts(pages, n)
	for h, d := range doms {
		dp := d.seen.counts()
		sum.domPeriods[h] = dp
		sum.Domains = append(sum.Domains, DomainVisitors{Domain: h, Requests: d.req, Visitors: peak(dp)})
	}
	sort.Slice(sum.Domains, func(i, j int) bool {
		if sum.Domains[i].Requests != sum.Domains[j].Requests {
			return sum.Domains[i].Requests > sum.Domains[j].Requests
		}
		return sum.Domains[i].Domain < sum.Domains[j].Domain
	})
	sum.finish()
	return sum
}
