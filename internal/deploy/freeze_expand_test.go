package deploy

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestFreezeSpans(t *testing.T) {
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) // a Sunday
	to := from.AddDate(0, 0, 14)

	got, err := NamedSpans(store.DeployFreeze{Enabled: true, Kind: store.FreezeKindWeekly, Timezone: "UTC",
		Weekdays: []int{5}, StartTime: "22:00", DurationMinutes: 48 * 60}, from, to, 50)
	if err != nil {
		t.Fatal(err)
	}
	// The Friday before the range still covers its first day.
	if len(got) != 3 {
		t.Fatalf("named spans = %d, want 3", len(got))
	}

	got, err = WindowSpans(store.DeployFreezeWindow{Cron: "0 9 * * 1", Duration: time.Hour}, from, to, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Start.Hour() != 9 {
		t.Fatalf("window spans = %+v", got)
	}
}
