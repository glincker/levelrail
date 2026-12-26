package mcptools

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDeployProgressRisesAndIsSilentWithoutToken(t *testing.T) {
	deployProgress(context.Background())(apiclient.DeployAttemptResource{ID: "d1"})

	var got []float64
	var last string
	ctx := context.WithValue(context.Background(), progressKey{}, &progressSink{send: func(_ context.Context, n float64, m string) {
		got, last = append(got, n), m
	}})
	report := deployProgress(ctx)
	report(apiclient.DeployAttemptResource{ID: "d1", Status: "building"})
	report(apiclient.DeployAttemptResource{ID: "d1", Status: "rolling_out"})
	if len(got) != 2 || got[1] <= got[0] || !strings.Contains(last, "rolling_out") {
		t.Fatalf("progress %v %q", got, last)
	}
}
