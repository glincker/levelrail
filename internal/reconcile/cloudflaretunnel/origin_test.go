package cloudflaretunnel

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tunnelpeer"
)

type originRuntime struct {
	*fakeRuntime
	answer *string
	probes *int
}

func (r originRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	if cmd[0] != "sh" {
		return r.fakeRuntime.Exec(ctx, id, cmd)
	}
	*r.probes++
	return io.NopCloser(strings.NewReader(*r.answer)), nil
}

func TestReconcileReportsBlockedOrigin(t *testing.T) {
	t.Cleanup(tunnelpeer.Disable)
	answer, probes, now := "443 blocked\n", 0, time.Now()
	rt := originRuntime{newFakeRuntime(), &answer, &probes}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}},
		&fakeTokens{value: "tok", set: true}, rt, WithContainerPrefix("Blocked"), WithOriginPorts(443))
	c.now = func() time.Time { return now }
	pass := func() reconcile.Condition {
		t.Helper()
		res, err := c.Reconcile(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return res.Conditions[0]
	}

	got := pass()
	if got.Status != reconcile.ConditionFalse || got.Reason != ReasonOriginBlocked ||
		!strings.Contains(got.Message, "Blocked-cloudflared-edge") ||
		!strings.Contains(got.Message, "\nsudo ufw allow from 10.88.0.0/24 to any port 443 proto tcp") {
		t.Fatalf("condition = %+v", got)
	}
	if rt.containers["Blocked-cloudflared-probe"] != nil {
		t.Error("probe container was left behind")
	}
	answer = "443 open\n"
	if got = pass(); got.Reason != ReasonOriginBlocked || probes != 1 {
		t.Errorf("rate limit: reason=%s probes=%d", got.Reason, probes)
	}
	now = now.Add(defaultProbeRetry)
	if got = pass(); got.Status != reconcile.ConditionTrue || probes != 2 {
		t.Errorf("after the rule: %+v probes=%d", got, probes)
	}
}

func TestParseRoutedPorts(t *testing.T) {
	logs := `INF Updated to new configuration config="{\"ingress\":[{\"service\":\"http://host.docker.internal:9\"}]}"
INF Updated to new configuration config="{\"ingress\":[{\"service\":\"https://host.docker.internal\"},{\"service\":\"http://host.docker.internal:8080\"}]}" version=2
`
	if got := parseRoutedPorts(logs); !slices.Equal(got, []int{443, 8080}) {
		t.Errorf("ports = %v", got)
	}
}
