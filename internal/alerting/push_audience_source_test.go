package alerting

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakeAppSource struct {
	fakeDomainOwners
	err error
}

func (f fakeAppSource) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	return &store.DesiredService{Name: name}, nil
}

func (f fakeAppSource) GetServiceSetMembership(_ context.Context, name string) (store.ServiceSetMembership, error) {
	if name != "db-0" {
		return store.ServiceSetMembership{}, f.err
	}
	return store.ServiceSetMembership{ParentService: "db", InstanceKey: "0"}, f.err
}

func TestEngineSendEvent_AudienceUsesAppSource(t *testing.T) {
	apps := fakeAppSource{fakeDomainOwners: fakeDomainOwners{owner: "web", found: true}}
	tests := []struct {
		name, resource string
		src            fakeAppSource
		want           PushAudience
	}{
		{"domain rule reaches the owning app", "domain:shop.example.com", apps, PushAudience{AppName: "web", AdminOnly: true}},
		{"child instance uses the parent", "service:db-0", apps, PushAudience{AppName: "db"}},
		{"ordinary service is unchanged", "service:web", apps, PushAudience{AppName: "web"}},
		{"membership error narrows", "service:db-0", fakeAppSource{err: errors.New("boom")}, PushAudience{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sender := &fakePushSender{}
			engine := NewEngine(newTestDeployNotifyDB(t), nil, nil, nil, nil, nil, 0, 0, nil, 0, 0, nil, 0, 0, tc.src, nil, 0, nil, 0,
				func(r Rule) Notifier { return NewNotifier(nil, nil, sender, r) }, nil)
			_ = engine.sendEvent(context.Background(), Event{Rule: Rule{ID: "rul_1", Name: "r", ResourceID: tc.resource, NotifyKind: NotifyWebpush}})
			if sender.audience != tc.want {
				t.Errorf("audience = %+v, want %+v", sender.audience, tc.want)
			}
		})
	}
}
