package statuspage

import (
	"strings"
	"testing"
	"time"
)

func TestRenderResponseCharts(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	out, err := RenderResponseCharts([]ResponseSeries{
		{Name: "<API>", Points: []ResponsePoint{{At: at, LatencyMS: 0}, {At: at.Add(time.Minute), LatencyMS: 100}}},
		{Name: "Lonely", Points: []ResponsePoint{{At: at, LatencyMS: 5}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{"&lt;API&gt;", `points="0.0,76.0 600.0,4.0"`, "High 100 ms"} {
		if !strings.Contains(got, want) {
			t.Errorf("chart misses %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{"<script", "Lonely"} {
		if strings.Contains(got, bad) {
			t.Errorf("chart contains %q", bad)
		}
	}
	if empty, err := RenderResponseCharts(nil); err != nil || empty != nil {
		t.Errorf("empty = %q, %v", empty, err)
	}
}
