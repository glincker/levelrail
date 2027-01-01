package alerting

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/platformreceipt"
	"github.com/glincker/levelrail/internal/sincehealthy"
)

func TestWeeklyDigestReceiptAndSinceHealthy(t *testing.T) {
	t.Parallel()
	src := WeeklySources{
		Receipt: func(context.Context, time.Time, time.Time) (platformreceipt.Receipt, error) {
			return platformreceipt.Receipt{
				AutoRollbacks:     platformreceipt.Count{Status: platformreceipt.AtLeast, N: 2},
				UnhealthyRestarts: platformreceipt.Count{Status: platformreceipt.NotMeasured, N: 9},
			}, nil
		},
		SinceHealthy: func(_ context.Context, app string) (sincehealthy.Result, error) {
			res := sincehealthy.Result{App: app}
			for _, title := range []string{"one", "two", "three", "four"} {
				res.Entries = append(res.Entries, sincehealthy.Entry{Title: title})
			}
			return res, nil
		},
	}
	f := WeeklyFacts{}
	addDigestChanges(context.Background(), &f, src, []string{"web"}, slog.Default())
	_, text, _ := RenderWeeklyDigest(f)
	for _, want := range []string{
		"Done by the platform: at least 2 automatic rollbacks\n",
		"Changed since healthy, web: two; three; four (1 earlier not shown)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("digest lacks %q:\n%s", want, text)
		}
	}
}
