package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Calendar scopes: names lists hosts, counts keeps every title generic.
const (
	tlsCalendarScopeNames  = "names"
	tlsCalendarScopeCounts = "counts"
)

// tlsICSFoldLimit is the longest content line in octets before folding (RFC 5545).
const tlsICSFoldLimit = 75

// tlsExpiryEvent is one certificate expiry, whatever kind of certificate it is.
type tlsExpiryEvent struct {
	Kind     string // library, custom, acme or internal_ca
	Key      string // stable identity inside Kind
	Name     string
	Hosts    []string
	NotAfter time.Time
	Renew    string
}

// uid is keyed with a server secret, so a feed holder cannot test whether a host has a certificate.
func (e tlsExpiryEvent) uid(key []byte) string {
	// ref: 2351ee309965
	m := hmac.New(sha256.New, key)
	m.Write([]byte(e.Kind + "|" + e.Key))
	return hex.EncodeToString(m.Sum(nil)[:12]) + "@levelrail-tls"
}

// tlsICSEscape escapes TEXT values per RFC 5545.
func tlsICSEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// tlsICSFold splits a content line at 75 octets without cutting a UTF-8 character.
func tlsICSFold(line string) string {
	if len(line) <= tlsICSFoldLimit {
		return line
	}
	var b strings.Builder
	limit := tlsICSFoldLimit
	for len(line) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		b.WriteString(line[:cut])
		b.WriteString("\r\n ")
		line = line[cut:]
		limit = tlsICSFoldLimit - 1
	}
	b.WriteString(line)
	return b.String()
}

func tlsICSLine(b *strings.Builder, line string) {
	b.WriteString(tlsICSFold(line))
	b.WriteString("\r\n")
}

var tlsICSKindLabel = map[string]string{
	"library": "library certificate", "custom": "uploaded certificate",
	"acme": "automatic certificate", "internal_ca": "internal CA root",
}

// renderTLSCalendar builds the feed; counts scope never names a host or certificate.
func renderTLSCalendar(events []tlsExpiryEvent, scope string, alarmDays []int, now time.Time, uidKey []byte) string {
	var b strings.Builder
	tlsICSLine(&b, "BEGIN:VCALENDAR")
	tlsICSLine(&b, "VERSION:2.0")
	tlsICSLine(&b, "PRODID:-//Levelrail//Certificate expiry//EN")
	tlsICSLine(&b, "CALSCALE:GREGORIAN")
	tlsICSLine(&b, "X-WR-CALNAME:Levelrail certificate expiry")
	stamp := now.UTC().Format("20060102T150405Z")
	for _, e := range events {
		day := e.NotAfter.UTC()
		summary, desc := "TLS expires: "+e.Name, e.Renew
		if scope == tlsCalendarScopeCounts {
			summary = "TLS expires: " + tlsICSKindLabel[e.Kind]
		} else if len(e.Hosts) > 0 {
			desc = "Hosts: " + strings.Join(e.Hosts, ", ") + "\n" + e.Renew
		}
		tlsICSLine(&b, "BEGIN:VEVENT")
		tlsICSLine(&b, "UID:"+e.uid(uidKey))
		tlsICSLine(&b, "DTSTAMP:"+stamp)
		tlsICSLine(&b, "DTSTART;VALUE=DATE:"+day.Format("20060102"))
		tlsICSLine(&b, "DTEND;VALUE=DATE:"+day.AddDate(0, 0, 1).Format("20060102"))
		tlsICSLine(&b, "SUMMARY:"+tlsICSEscape(summary))
		tlsICSLine(&b, "DESCRIPTION:"+tlsICSEscape(desc))
		tlsICSLine(&b, "TRANSP:TRANSPARENT")
		for _, d := range alarmDays {
			tlsICSLine(&b, "BEGIN:VALARM")
			tlsICSLine(&b, "ACTION:DISPLAY")
			tlsICSLine(&b, "DESCRIPTION:"+tlsICSEscape(summary))
			tlsICSLine(&b, "TRIGGER:-P"+strconv.Itoa(d)+"D")
			tlsICSLine(&b, "END:VALARM")
		}
		tlsICSLine(&b, "END:VEVENT")
	}
	tlsICSLine(&b, "END:VCALENDAR")
	return b.String()
}
