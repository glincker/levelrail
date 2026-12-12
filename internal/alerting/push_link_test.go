package alerting

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type linkCapture struct {
	link PushLink
	body string
}

func (c *linkCapture) Send(ctx context.Context, _, body string, _ PushAudience) error {
	c.link, c.body = PushLinkFrom(ctx), body
	return nil
}

func TestPushLinkAlertSend(t *testing.T) {
	send := func(ev Event) *linkCapture {
		c := &linkCapture{}
		if err := NewNotifier(nil, nil, c, ev.Rule).Notify(context.Background(), ev); err != nil {
			t.Fatalf("Notify() error = %v", err)
		}
		return c
	}
	rule := Rule{ID: "r1", Name: "crash", ResourceID: "service:web", NotifyKind: NotifyWebpush, Runbook: "token=hunter2"}
	fired := send(Event{Rule: rule, LogLines: []string{"password=hunter2"}, LogNotice: "hunter2", CustomText: "hunter2"})
	if fired.link.URL != "/apps/web/alerts" {
		t.Errorf("URL = %q", fired.link.URL)
	}
	if strings.Contains(fired.body, "hunter2") {
		t.Errorf("body leaks event text: %q", fired.body)
	}
	if got := send(Event{Rule: rule, Resolved: true}).link.Tag; got != fired.link.Tag {
		t.Errorf("resolved tag = %q, want %q", got, fired.link.Tag)
	}
	for _, other := range []Rule{
		{ID: "r2", ResourceID: "service:web", NotifyKind: NotifyWebpush},
		{ID: "r1", ResourceID: "service:api", NotifyKind: NotifyWebpush},
	} {
		if got := send(Event{Rule: other}).link.Tag; got == fired.link.Tag {
			t.Errorf("rule %s on %s shares a tag", other.ID, other.ResourceID)
		}
	}
	if got := send(Event{Rule: Rule{ID: "r3", ResourceID: "node:n1", NotifyKind: NotifyWebpush}}).link.URL; got != "/alerts" {
		t.Errorf("non app URL = %q", got)
	}
}

func TestPushLinkDeploySend(t *testing.T) {
	send := func(target DeployTarget, ev DeployOutcome) *linkCapture {
		c := &linkCapture{}
		if err := sendDeployOutcome(context.Background(), nil, nil, c, target, ev); err != nil {
			t.Fatalf("sendDeployOutcome() error = %v", err)
		}
		return c
	}
	target := DeployTarget{ID: "t1", NotifyKind: NotifyWebpush}
	failed := send(target, DeployOutcome{AppName: "web", Image: "web:2", AttemptID: "dep_2", Error: "key=hunter2",
		LogLines: []string{"hunter2"}, CustomText: "hunter2", ReleaseNotes: "hunter2"})
	if failed.link.URL != "/apps/web/deploys/dep_2/logs" {
		t.Errorf("URL = %q", failed.link.URL)
	}
	if strings.Contains(failed.body, "hunter2") {
		t.Errorf("body leaks event text: %q", failed.body)
	}
	next := send(target, DeployOutcome{AppName: "web", Image: "pipeline: step said hunter2", Succeeded: true})
	if next.link.URL != "/apps/web/deploys" || next.link.Tag != failed.link.Tag {
		t.Errorf("link = %+v, want the deploy list and tag %q", next.link, failed.link.Tag)
	}
	if strings.Contains(next.body, "hunter2") {
		t.Errorf("body leaks a free text image: %q", next.body)
	}
	if got := send(target, DeployOutcome{AppName: "api"}).link.Tag; got == failed.link.Tag {
		t.Error("two apps share a tag")
	}
}

type pushApps map[string]string

func (p pushApps) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	if _, ok := p[name]; !ok {
		return nil, store.ErrServiceNotFound
	}
	return &store.DesiredService{Name: name}, nil
}

func (p pushApps) GetServiceSetMembership(_ context.Context, name string) (store.ServiceSetMembership, error) {
	return store.ServiceSetMembership{ParentService: p[name]}, nil
}

func TestPushLinkResolvesApp(t *testing.T) {
	apps := pushApps{"web": "", "db-0": "db"}
	for resource, want := range map[string]string{
		"service:web":  "/apps/web/alerts",
		"service:db-0": "/apps/db/alerts",
		"service:gone": "/alerts",
		"node:n1":      "/alerts",
	} {
		c := &linkCapture{}
		rule := Rule{ID: "r1", ResourceID: resource, NotifyKind: NotifyWebpush}
		ctx := resolvePushApp(context.Background(), apps, resource)
		if err := NewNotifier(nil, nil, c, rule).Notify(ctx, Event{Rule: rule}); err != nil {
			t.Fatalf("Notify() error = %v", err)
		}
		if c.link.URL != want {
			t.Errorf("%s URL = %q, want %q", resource, c.link.URL, want)
		}
	}
}

func TestWithAckOnlyForFiringRules(t *testing.T) {
	base := PushLink{URL: "/alerts"}
	if got := withAck(base, Event{Rule: Rule{ID: "r 1&x"}}).AckURL; got != "/alerts?ack=r+1%26x" {
		t.Fatalf("AckURL = %q", got)
	}
	for _, ev := range []Event{{Rule: Rule{ID: "r1"}, Resolved: true}, {}} {
		if got := withAck(base, ev).AckURL; got != "" {
			t.Fatalf("AckURL = %q, want none", got)
		}
	}
}

type audienceCapture struct {
	linkCapture
	title string
	aud   PushAudience
}

func (c *audienceCapture) Send(ctx context.Context, title, body string, aud PushAudience) error {
	c.title, c.aud = title, aud
	return c.linkCapture.Send(ctx, title, body, aud)
}

func TestApprovalPushCarriesOnlyTheID(t *testing.T) {
	c := &audienceCapture{}
	d := NewDeployDispatcher(newTestDB(t), nil, nil, c, nil)
	info := ApprovalRequestInfo{ApprovalID: "dap_1", ServiceName: "web", Image: "key=hunter2",
		RequestedBy: "hunter2", RequesterUserID: "user_1"}
	if err := d.SendApprovalRequest(context.Background(), NotificationChannel{ID: "c1", Kind: NotifyWebpush}, info); err != nil {
		t.Fatalf("SendApprovalRequest() error = %v", err)
	}
	want := PushLink{URL: "/approvals?approval=dap_1", Tag: c.link.Tag,
		ApproveURL: "/approvals?approval=dap_1&decide=approve", RejectURL: "/approvals?approval=dap_1&decide=reject"}
	if c.link != want {
		t.Errorf("link = %+v", c.link)
	}
	if strings.Contains(c.title+c.body, "hunter2") {
		t.Errorf("push leaks request text: %q %q", c.title, c.body)
	}
	if !c.aud.DeployOnly || c.aud.ExcludeUserID != "user_1" || c.aud.AppName != "web" {
		t.Errorf("audience = %+v", c.aud)
	}
}
