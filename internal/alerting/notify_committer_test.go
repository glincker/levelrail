package alerting

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type committerFake struct{ order *[]string }

func (committerFake) GetDeployAttempt(context.Context, string) (*store.DeployAttempt, error) {
	return &store.DeployAttempt{CommitSHA: "abc123"}, nil
}

func (committerFake) ClaimCommitterNotice(context.Context, string, string, string) (string, bool, error) {
	return "dev@example.com", true, nil
}

func (committerFake) GetUserByEmail(context.Context, string) (*store.User, error) {
	return &store.User{ID: "u1"}, nil
}

func (f committerFake) Send(context.Context, string, string, string) error {
	*f.order = append(*f.order, "mail")
	return nil
}

func TestCommitterMailGoesOutAfterTheOtherChannels(t *testing.T) {
	db := newTestDeployNotifyDB(t)
	ctx := context.Background()
	var order []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		order = append(order, "channel")
	}))
	defer srv.Close()
	if err := db.SaveNotificationChannel(ctx, NotificationChannel{ID: "chn_1", Name: "Hook", Kind: NotifyGeneric, NotifyURL: srv.URL, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployTarget(ctx, DeployTarget{ID: "dnt_1", ResourceID: "service:web", ChannelID: "chn_1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	fake := committerFake{order: &order}
	d := NewDeployDispatcher(db, srv.Client(), nil, nil, nil).WithCommitterNotifier(&CommitterNotifier{Store: fake, Sender: fake})
	d.Dispatch(ctx, "service:web", DeployOutcome{AppName: "web", Image: "web:1", AttemptID: "dep_1", Error: "boom"})
	if !slices.Equal(order, []string{"channel", "mail"}) {
		t.Fatalf("order = %v", order)
	}
}
