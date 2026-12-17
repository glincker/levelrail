package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tokenhash"
)

var testCalendarKey = []byte("test-key")

func calendarTestEvents() []tlsExpiryEvent {
	return []tlsExpiryEvent{{
		Kind: "library", Key: "c1", Name: "Corp; wildcard, 2026 " + strings.Repeat("long name ", 12),
		Hosts: []string{"a.internal.example", "b.internal.example"}, NotAfter: time.Date(2027, 3, 4, 10, 0, 0, 0, time.UTC),
		Renew: "Renew: upload a new version.",
	}}
}

func TestTLSCalendarICSIsValid(t *testing.T) {
	out := renderTLSCalendar(calendarTestEvents(), tlsCalendarScopeNames, []int{14, 3}, time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), testCalendarKey)
	if strings.Count(out, "\n") != strings.Count(out, "\r\n") {
		t.Fatal("every line must end in CRLF")
	}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		if len(line) > 75 {
			t.Fatalf("line not folded: %d octets", len(line))
		}
	}
	unfolded := strings.ReplaceAll(out, "\r\n ", "")
	for _, want := range []string{
		"BEGIN:VCALENDAR\r\n", "DTSTART;VALUE=DATE:20270304\r\n", "DTEND;VALUE=DATE:20270305\r\n",
		`SUMMARY:TLS expires: Corp\; wildcard\, 2026`, "TRIGGER:-P14D\r\n", "TRIGGER:-P3D\r\n", "END:VCALENDAR\r\n",
	} {
		if !strings.Contains(unfolded, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(unfolded, "BEGIN:VALARM") != 2 {
		t.Error("want one alarm per reminder day")
	}
	again := renderTLSCalendar(calendarTestEvents(), tlsCalendarScopeNames, nil, time.Now(), testCalendarKey)
	if !strings.Contains(again, "UID:"+calendarTestEvents()[0].uid(testCalendarKey)) {
		t.Error("UID must be stable")
	}
}

func TestTLSCalendarCountsScopeHidesNames(t *testing.T) {
	out := renderTLSCalendar(calendarTestEvents(), tlsCalendarScopeCounts, []int{3}, time.Now(), testCalendarKey)
	if strings.Contains(out, "internal.example") || strings.Contains(out, "Corp") {
		t.Fatal("counts scope must not name hosts or certificates")
	}
}

func TestTLSCalendarTokenMatch(t *testing.T) {
	tokens := []store.TLSCalendarToken{{ID: "a", TokenHash: tokenhash.Sum("lrcal_good")}, {ID: "b", TokenHash: tokenhash.Sum("lrcal_other")}}
	if got, ok := matchTLSCalendarToken(tokens, "lrcal_good"); !ok || got.ID != "a" {
		t.Fatal("valid token must match")
	}
	for _, bad := range []string{"", "lrcal_goo", "lrcal_good ", "x"} {
		if _, ok := matchTLSCalendarToken(tokens, bad); ok {
			t.Fatalf("%q must not match", bad)
		}
	}
	if _, ok := matchTLSCalendarToken(nil, "lrcal_good"); ok {
		t.Fatal("a revoked token is absent from the list and must not match")
	}
}

func TestTLSDigestContent(t *testing.T) {
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	out := renderTLSDigest(tlsDigestInput{
		Now: now, DaysOut: 30,
		Expiring: []tlsExpiryEvent{{Kind: "acme", Name: "app.example.com", NotAfter: now.AddDate(0, 0, 9)}},
		Renewed:  []string{"corp-wildcard"},
		Failed:   []tlsServedHost{{Host: "down.example.com", Status: tlsServedError}},
		Mismatch: []tlsServedHost{{Host: "old.example.com", Status: tlsServedMismatch}},
	})
	for _, want := range []string{"next 30 days", "Expiring: 1", "app.example.com (automatic certificate) in 9 days", "corp-wildcard", "down.example.com: handshake_error", "Served mismatches: 1", "old.example.com"} {
		if !strings.Contains(out, want) {
			t.Errorf("digest missing %q:\n%s", want, out)
		}
	}
}

func TestTLSDigestOffByDefaultAndSchedule(t *testing.T) {
	for _, d := range runtimesettings.Definitions() {
		if d.Key == runtimesettings.KeyTLSDigestEnabled && d.Default != "false" {
			t.Fatal("the digest must be off by default")
		}
	}
	mon8 := time.Date(2026, 12, 14, 8, 30, 0, 0, time.UTC) // a Monday
	if !tlsDigestDue(mon8, time.Time{}, 1, 8) {
		t.Error("due on the chosen weekday and hour")
	}
	if tlsDigestDue(mon8, mon8.Add(-time.Hour), 1, 8) {
		t.Error("never twice in one week")
	}
	if tlsDigestDue(mon8.Add(24*time.Hour), time.Time{}, 1, 8) {
		t.Error("not due on another weekday")
	}
}

func TestTLSCalendarUIDIsKeyed(t *testing.T) {
	e := calendarTestEvents()[0]
	if e.uid([]byte("a")) == e.uid([]byte("b")) {
		t.Fatal("the UID must depend on the server secret")
	}
	if strings.Contains(e.uid(testCalendarKey), e.Key) {
		t.Fatal("the UID must not carry the key")
	}
}

func TestTLSCalendarUIDsStableAcrossRouters(t *testing.T) {
	rt1, db := newTestRouter(t)
	rt2 := &Router{domainTLSCert: db}
	k1, err := rt1.tlsCalendarUIDKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	k2, err := rt2.tlsCalendarUIDKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	e := calendarTestEvents()[0]
	if e.uid(k1) != e.uid(k2) || len(k1) != 32 {
		t.Fatal("event ids must be equal across routers on one store")
	}
}
