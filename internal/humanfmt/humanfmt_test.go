package humanfmt

import (
	"testing"
	"time"
)

func TestBytes(t *testing.T) {
	for n, want := range map[int64]string{
		0:           "0 B",
		1023:        "1023 B",
		1024:        "1.0 KiB",
		1536 * 1024: "1.5 MiB",
		3 << 30:     "3.0 GiB",
		2 << 40:     "2.0 TiB",
	} {
		if got := Bytes(n); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Minute:     "0s",
		59 * time.Second: "59s",
		90 * time.Second: "1m",
		47 * time.Hour:   "47h",
		48 * time.Hour:   "2d",
	} {
		if got := Age(d); got != want {
			t.Errorf("Age(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	if got := Ago(now, now.Add(-3*time.Hour)); got != "3h ago" {
		t.Errorf("Ago = %q", got)
	}
	if got := Ago(now, time.Time{}); got != "-" {
		t.Errorf("Ago(zero) = %q", got)
	}
}
