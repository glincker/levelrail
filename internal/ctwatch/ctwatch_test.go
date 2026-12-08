package ctwatch

import (
	"context"
	"testing"
	"time"
)

type fakeFetcher struct{ body string }

func (f fakeFetcher) Fetch(context.Context, string) ([]byte, error) { return []byte(f.body), nil }

const fixture = `[
 {"id":1,"serial_number":"0A1B","name_value":"app.example.com","issuer_name":"Fake CA","not_before":"2026-11-01T00:00:00","not_after":"2027-02-01T00:00:00"},
 {"id":2,"serial_number":"ff02","name_value":"app.example.com\nwww.example.com","issuer_name":"Rogue CA","not_before":"2026-11-20T00:00:00","not_after":"2027-02-20T00:00:00"},
 {"id":3,"serial_number":"cc03","name_value":"app.example.com","issuer_name":"Old CA","not_before":"2025-01-01T00:00:00","not_after":"2025-04-01T00:00:00"},
 {"id":4,"serial_number":"","name_value":"bad","not_before":"x","not_after":"y"}
]`

func TestCheckFlagsOnlyUnknownLiveCerts(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	since := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	known := map[string]bool{NormalizeSerial("0a:1b"): true}
	got, err := Check(context.Background(), fakeFetcher{fixture}, "app.example.com", known, since, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Serial != "ff02" || got[0].Issuer != "Rogue CA" {
		t.Fatalf("want only the unknown live cert ff02, got %+v", got)
	}
}

func TestValidTemplate(t *testing.T) {
	if err := ValidTemplate("https://ct.example/?q=%s&output=json"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "ftp://x/%s", "https://x/", "https://x/%s/%s"} {
		if ValidTemplate(bad) == nil {
			t.Fatalf("%q should be refused", bad)
		}
	}
}
