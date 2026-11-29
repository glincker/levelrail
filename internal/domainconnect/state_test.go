package domainconnect

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func TestStateRoundTrip(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tok, err := SignState(testKey, "https://dash.example.com", "example.com", "n1", 15*time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	c, err := VerifyState(testKey, tok, "https://dash.example.com", now.Add(time.Minute))
	if err != nil || c.Domain != "example.com" || c.Nonce != "n1" {
		t.Fatalf("claims %+v err %v", c, err)
	}
}

func TestStateMACRejectsTamper(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tok, _ := SignState(testKey, "https://dash.example.com", "example.com", "n1", time.Minute, now)
	p, m, _ := strings.Cut(tok, ".")
	other, _ := SignState(testKey, "https://dash.example.com", "evil.example.org", "n1", time.Minute, now)
	op, _, _ := strings.Cut(other, ".")
	for name, bad := range map[string]string{
		"payload swapped": op + "." + m,
		"mac flipped":     p + "." + m[:len(m)-2] + "AA",
		"no dot":          p,
		"empty":           "",
		"garbage":         "!!.!!",
	} {
		if _, err := VerifyState(testKey, bad, "https://dash.example.com", now); !errors.Is(err, ErrBadState) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := VerifyState([]byte("another key of enough length!!"), tok, "https://dash.example.com", now); !errors.Is(err, ErrBadState) {
		t.Errorf("wrong key: %v", err)
	}
	if _, err := VerifyState(nil, tok, "https://dash.example.com", now); err == nil {
		t.Error("missing key accepted")
	}
}

func TestStateExpires(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tok, _ := SignState(testKey, "https://dash.example.com", "example.com", "n1", time.Minute, now)
	if _, err := VerifyState(testKey, tok, "https://dash.example.com", now.Add(time.Minute)); !errors.Is(err, ErrStateExpired) {
		t.Fatalf("err = %v", err)
	}
	if _, err := VerifyState(testKey, tok, "https://dash.example.com", now.Add(59*time.Second)); err != nil {
		t.Fatal(err)
	}
}

func TestStateWrongOrigin(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tok, _ := SignState(testKey, "https://dash.example.com", "example.com", "n1", time.Minute, now)
	if _, err := VerifyState(testKey, tok, "https://evil.example.org", now); !errors.Is(err, ErrStateOrigin) {
		t.Fatalf("err = %v", err)
	}
}

func TestSignStateRefusesBadInput(t *testing.T) {
	now := time.Now()
	if _, err := SignState([]byte("short"), "o", "d", "n", time.Minute, now); err == nil {
		t.Error("short key accepted")
	}
	if _, err := SignState(testKey, "", "d", "n", time.Minute, now); err == nil {
		t.Error("empty origin accepted")
	}
	if _, err := SignState(testKey, "o", "d", "n", 0, now); err == nil {
		t.Error("zero ttl accepted")
	}
	a, _ := NewNonce()
	b, _ := NewNonce()
	if a == "" || a == b {
		t.Error("nonce not random")
	}
}

func TestReturnURLAllowList(t *testing.T) {
	for _, v := range []string{"", "http://dash.example.com/x", "ftp://dash.example.com", "javascript:alert(1)", "https://u:p@dash.example.com/", "//dash.example.com", "https://", "http://localhost.example.com/", "http://127.0.0.2/", "/relative"} {
		if _, _, err := ParseReturnURL(v); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
	for v, origin := range map[string]string{
		"https://dash.example.com/settings?a=1": "https://dash.example.com",
		"http://localhost:8080/x":               "http://localhost:8080",
		"http://127.0.0.1:3000/":                "http://127.0.0.1:3000",
	} {
		_, got, err := ParseReturnURL(v)
		if err != nil || got != origin {
			t.Errorf("%q: origin %q err %v", v, got, err)
		}
	}
}
