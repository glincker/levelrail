package ingress

import (
	"net/netip"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficclass"
)

func TestSummarizeVisitors(t *testing.T) {
	l := NewAccessLog(100)
	now := time.Now()
	add := func(host, ip, path, ref string, status int, ago time.Duration) {
		l.Record("k", AccessRecord{Time: now.Add(-ago), Host: host, Path: path, Status: status, Referrer: ref, Method: "GET", Class: trafficclass.Page, Client: netip.MustParseAddr(ip)})
	}
	add("a.test:443", "10.0.0.1", "/", "news.test", 200, time.Minute)
	add("a.test", "10.0.0.1", "/x", "", 404, 2*time.Minute)
	add("a.test", "10.0.0.2", "/", "news.test", 200, 3*time.Minute)
	add("b.test", "10.0.0.3", "/", "", 502, time.Minute)
	all := l.Summarize([]string{"k"}, VisitorSummaryOptions{Since: now.Add(-time.Hour), Until: now})
	if all.Requests != 4 || all.Visitors != 2 || all.Status["5xx"] != 1 || all.Status["4xx"] != 1 {
		t.Fatalf("all: %+v", all)
	}
	one := l.Summarize([]string{"k"}, VisitorSummaryOptions{Domain: "a.test", Since: now.Add(-time.Hour), Until: now})
	if one.Requests != 3 || one.Visitors != 2 || one.TopPaths[0].Label != "/" || one.TopRefs[0].Count != 2 || len(one.Series) != visitorSeriesBuckets {
		t.Fatalf("domain: %+v", one)
	}
	if h1, h2 := l.visitorHash("10.0.0.1", now, time.Hour), l.visitorHash("10.0.0.1", now.Add(2*time.Hour), time.Hour); h1 == h2 {
		t.Fatal("hash must change when the salt period rolls")
	}
}

func TestVisitorsCountHumansOnlyAndSplitOtherTraffic(t *testing.T) {
	l := NewAccessLog(100)
	now := time.Now()
	add := func(class trafficclass.Class, ip string, status int) {
		l.Record("k", AccessRecord{Time: now.Add(-time.Minute), Host: "a.test", Method: "GET", Path: "/", Status: status, Class: class, Client: netip.MustParseAddr(ip)})
	}
	add(trafficclass.Page, "10.0.0.1", 200)
	add(trafficclass.Bot, "10.0.0.2", 200)
	add(trafficclass.Monitor, "10.0.0.3", 200)
	add(trafficclass.API, "10.0.0.4", 500)
	add(trafficclass.Asset, "10.0.0.5", 200)
	add(trafficclass.Ignored, "10.0.0.6", 200)
	add(trafficclass.Page, "10.0.0.7", 404)
	add(trafficclass.API, "10.0.0.8", 101)
	sum := l.Summarize([]string{"k"}, VisitorSummaryOptions{Since: now.Add(-time.Hour), Until: now})
	if sum.Visitors != 1 || sum.Requests != 7 {
		t.Fatalf("visitors %d requests %d, want 1 and 7 (ignored never counts)", sum.Visitors, sum.Requests)
	}
	want := OtherTraffic{Bots: 1, Monitors: 1, API: 2, Assets: 1, Errors: 2}
	if sum.Other != want {
		t.Fatalf("other = %+v, want %+v", sum.Other, want)
	}
	if sum.Status["2xx"] != 5 {
		t.Fatalf("101 must count as 2xx: %v", sum.Status)
	}
}

func TestVisitorsFoldIPv6AndCountOncePerPeriod(t *testing.T) {
	l := NewAccessLog(100)
	// A fixed instant in the middle of a salt period so both reads share it.
	period := l.saltPeriod()
	mid := time.Now().Truncate(period).Add(period / 2)
	next := mid.Add(period)
	add := func(ip string, at time.Time) {
		l.Record("k", AccessRecord{Time: at, Host: "a.test", Method: "GET", Path: "/", Status: 200, Class: trafficclass.Page, Client: netip.MustParseAddr(ip)})
	}
	add("2001:db8:1:2::1", mid)
	add("2001:db8:1:2:aaaa:bbbb:cccc:dddd", mid)
	add("2001:db8:1:3::1", mid)
	// The same device on the next day is another period, not another visitor on top.
	add("2001:db8:1:2::1", next)
	sum := l.Summarize([]string{"k"}, VisitorSummaryOptions{Since: mid.Add(-time.Hour), Until: next.Add(time.Hour)})
	if sum.Visitors != 2 {
		t.Fatalf("visitors = %d, want the busiest period (2 /64 prefixes), not 3 or 4", sum.Visitors)
	}
}

func TestMergeRollupsPeaksVisitorsPerPeriod(t *testing.T) {
	period := 24 * time.Hour
	day := time.Now().Truncate(period)
	live := VisitorSummary{Status: map[string]int{}, Series: make([]VisitorBucket, visitorSeriesBuckets),
		periods: map[int64]int{periodIndex(day, period): 3}}
	rows := []store.VisitorRollup{
		{App: "web", Domain: "a.test", HourStart: day.Add(-30 * time.Hour), Epoch: 1, Requests: 5, Visitors: 4},
		{App: "web", Domain: "a.test", HourStart: day.Add(-29 * time.Hour), Epoch: 1, Requests: 5, Visitors: 3},
		// Same period after a restart: a second run must not add on top.
		{App: "web", Domain: "a.test", HourStart: day.Add(-28 * time.Hour), Epoch: 2, Requests: 5, Visitors: 6},
	}
	got := mergeRollups(live, rows, 9, day, day.Add(-48*time.Hour), day.Add(time.Hour), 10, period)
	if got.Visitors != 7 {
		t.Fatalf("visitors = %d, want 7 (largest run-period sum, hours of one run add up)", got.Visitors)
	}
	if got.Requests != 15 {
		t.Fatalf("requests = %d, want 15", got.Requests)
	}
}

func TestSessionsSplitOnTimeoutAndSeriesCountsHumanPages(t *testing.T) {
	l := NewAccessLog(100)
	l.SetVisitorSessionSource(func() time.Duration { return 30 * time.Minute })
	// Midday, so no visit crosses the daily visitor id rotation.
	now := time.Now().UTC().Truncate(24 * time.Hour).Add(-12 * time.Hour)
	add := func(class trafficclass.Class, ago time.Duration) {
		l.Record("k", AccessRecord{Time: now.Add(-ago), Host: "a.test", Method: "GET", Path: "/", Status: 200, Class: class, Client: netip.MustParseAddr("10.0.0.1")})
	}
	add(trafficclass.Page, 50*time.Minute)
	add(trafficclass.Page, 45*time.Minute)
	add(trafficclass.Page, 5*time.Minute)
	add(trafficclass.Bot, 4*time.Minute)
	sum := l.Summarize([]string{"k"}, VisitorSummaryOptions{Since: now.Add(-time.Hour), Until: now})
	pages := 0
	for _, b := range sum.Series {
		pages += b.Pages
	}
	if sum.Sessions != 2 || pages != 3 {
		t.Fatalf("sessions %d pages %d, want 2 and 3", sum.Sessions, pages)
	}
}

func TestRollupKeepsMonitorsViewsAndSessions(t *testing.T) {
	l := NewAccessLog(100)
	l.SetVisitorSessionSource(func() time.Duration { return 30 * time.Minute })
	now := time.Now()
	for i, class := range []trafficclass.Class{trafficclass.Page, trafficclass.Page, trafficclass.Monitor, trafficclass.Bot} {
		l.trackRollup("k", AccessRecord{Time: now.Add(time.Duration(i) * time.Second), Host: "a.test", Method: "GET", Path: "/", Status: 200, Class: class, Client: netip.MustParseAddr("10.0.0.1")})
	}
	a := l.hist.acc[rollupKey{key: "k", domain: "a.test", hour: now.Unix() / 3600}]
	if a == nil || a.monitors != 1 || a.views != 2 || a.sessions != 1 || a.classes[trafficclass.Bot] != 1 {
		t.Fatalf("acc = %+v", a)
	}
}
