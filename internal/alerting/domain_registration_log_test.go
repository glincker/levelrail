package alerting

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestEvaluateDomainRegistrationExpiryLogsFailedLookup(t *testing.T) {
	list := fakeDomainList{domains: []store.ServiceDomain{
		{Domain: "www.unknown.net", ServiceName: "web"}, {Domain: "api.unknown.net", ServiceName: "api"},
	}}
	var logs bytes.Buffer
	e := newTrafficTestEngine(newFakeRuleStore(), nil, nil, &spyNotifier{})
	e.logger = slog.New(slog.NewTextHandler(&logs, nil))
	e.SetTrafficSources(list, nil)
	e.SetRegistrationExpiry(fakeRegistration{})

	next, notices, err := e.EvaluateDomainRegistrationExpiry(context.Background(), Rule{ID: "rx", Kind: KindDomainRegistrationExpiry}, time.Now())
	if err != nil || next.Firing || len(notices) != 0 || next.LastValue != nil {
		t.Fatalf("firing=%v notices=%v value=%v err=%v, want no alert change", next.Firing, notices, next.LastValue, err)
	}
	got := logs.String()
	if strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, "domain=unknown.net") || !strings.Contains(got, "reason=") {
		t.Errorf("log = %q, want one warning with domain and reason", got)
	}
}
