package attention

import (
	"testing"
	"time"
)

func TestOfflineDriveItem(t *testing.T) {
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	if got := OfflineDriveItem("/mnt/usb", now.Add(-8*day), now, 7*day); len(got) != 1 {
		t.Fatalf("stale = %d items", len(got))
	}
	for name, got := range map[string][]Item{
		"fresh":      OfflineDriveItem("/mnt/usb", now.Add(-day), now, 7*day),
		"never seen": OfflineDriveItem("/mnt/usb", time.Time{}, now, 7*day),
		"off":        OfflineDriveItem("", now.Add(-8*day), now, 7*day),
	} {
		if len(got) != 0 {
			t.Errorf("%s: %d items", name, len(got))
		}
	}
}
