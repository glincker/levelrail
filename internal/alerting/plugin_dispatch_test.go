package alerting

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPluginChannelTestAndDeployNotice(t *testing.T) {
	ctx := context.Background()
	db := newTestDeployNotifyDB(t)
	sm, _ := newChannelSecretsManager(t)
	db.SetChannelSecrets(sm)
	db.SetPluginIdentity(fakePublishers{"example-notify": "key:a"}.identity)
	c := NotificationChannel{ID: "chn_1", Name: "P", Kind: "plugin:example-notify", NotifyURL: "tok-secret-1", Enabled: true}
	if err := db.SaveNotificationChannel(ctx, c); err != nil {
		t.Fatal(err)
	}
	stored, err := db.GetNotificationChannel(ctx, "chn_1")
	if err != nil {
		t.Fatal(err)
	}
	// An edit sends the masked value back, which must keep the sealed credential.
	stored.Name = "Renamed"
	if err := db.SaveNotificationChannel(ctx, *stored); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployTarget(ctx, DeployTarget{ID: "dnt_1", ResourceID: "service:web", ChannelID: "chn_1", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	rp := &recordingPlugins{}
	d := NewDeployDispatcher(db, nil, nil, nil, nil).WithPlugins(rp)
	if err := d.SendChannelTest(ctx, *stored); err != nil || rp.name != "example-notify" || rp.secret != "tok-secret-1" {
		t.Fatalf("test send = %+v, %v", rp, err)
	}
	d.Dispatch(ctx, "service:web", DeployOutcome{AppName: "web", Error: "err-detail", AISummary: "summary-detail", LogLines: []string{"boom"}})
	if rp.notice.Status != "firing" || strings.Join(rp.notice.LogLines, ",") != "err-detail,summary-detail,boom" {
		t.Fatalf("deploy notice = %+v", rp.notice)
	}
	for _, gated := range []string{"err-detail", "summary-detail", "boom"} {
		if strings.Contains(rp.notice.Body, gated) {
			t.Fatalf("body = %q, %q must travel in LogLines only", rp.notice.Body, gated)
		}
	}
	stored.MessageTemplate = "{{app}} broke: {{error}}"
	if err := db.SaveNotificationChannel(ctx, *stored); err != nil {
		t.Fatal(err)
	}
	d.Dispatch(ctx, "service:web", DeployOutcome{AppName: "web", Error: "err-detail"})
	if !strings.Contains(rp.notice.Body, "web broke") || strings.Contains(rp.notice.Body, "err-detail") {
		t.Fatalf("templated body = %q", rp.notice.Body)
	}

	if err := d.SendSystemNotice(ctx, *stored, "disk is almost full"); err != nil || rp.notice.Body != "disk is almost full" || rp.secret != "tok-secret-1" {
		t.Fatalf("notice = %+v, %v", rp, err)
	}
	rule := Rule{Name: "cpu", ChannelID: "chn_1", NotifyKind: stored.Kind, NotifyURL: stored.NotifyURL}
	if err := d.SendRuleTest(ctx, rule); err != nil || !strings.Contains(rp.notice.Title, RuleTestPrefix+"cpu") || rp.secret != "tok-secret-1" {
		t.Fatalf("rule test = %+v, %v", rp, err)
	}

	rp.err = errors.New("upstream rejected tok-secret-1")
	err = d.SendTest(ctx, c.Kind, "tok-secret-1")
	if !errors.Is(err, rp.err) || strings.Contains(err.Error(), "tok-secret-1") || !rp.notice.Unsaved {
		t.Fatalf("error = %v, notice = %+v", err, rp.notice)
	}
	rp.err = errors.New(`plugin: send via "example-notify" failed: timeout`)
	if err := d.SendTest(ctx, c.Kind, "tok"); !strings.HasPrefix(err.Error(), `plugin "example-notify" could not send: timeout.`) {
		t.Fatalf("error = %v, want one prefix", err)
	}
	if err := NewDeployDispatcher(db, nil, nil, nil, nil).SendTest(ctx, c.Kind, "tok"); !errors.Is(err, ErrPluginUnavailable) {
		t.Fatalf("no sender = %v", err)
	}
}

// fakePublishers maps an installed plugin's name to its publisher.
type fakePublishers map[string]string

func (f fakePublishers) identity(_ context.Context, name string) (string, error) { return f[name], nil }

func pluginChannelDB(t *testing.T, publishers fakePublishers) (*DB, ChannelSecrets) {
	t.Helper()
	db := newTestDeployNotifyDB(t)
	sm, _ := newChannelSecretsManager(t)
	db.SetChannelSecrets(sm)
	db.SetPluginIdentity(publishers.identity)
	return db, sm
}

func TestKindChangeAcrossPluginsNeverKeepsACredential(t *testing.T) {
	ctx := context.Background()
	const slackURL, token = "https://hooks.slack.com/services/T0/B0/x", "tok-secret-1"
	masks := []string{"(hidden)", "https://hooks.slack.com/(hidden)", "https://other.example/(hidden)", "x/(hidden)"}
	tests := []struct {
		name  string
		steps []NotificationChannel
		to    NotifyKind
	}{
		{"builtin to plugin", []NotificationChannel{{Kind: NotifySlack, NotifyURL: slackURL}}, "plugin:a"},
		{"plugin to builtin", []NotificationChannel{{Kind: "plugin:a", NotifyURL: token}}, NotifyGeneric},
		{"plugin to plugin of one publisher", []NotificationChannel{{Kind: "plugin:a", NotifyURL: token}}, "plugin:b"},
		{"through webpush", []NotificationChannel{{Kind: NotifySlack, NotifyURL: slackURL}, {Kind: NotifyWebpush, NotifyURL: "(hidden)"}}, "plugin:a"},
		{"through email", []NotificationChannel{{Kind: NotifySlack, NotifyURL: slackURL}, {Kind: NotifyEmail, NotifyURL: "ops@example.com"}}, "plugin:a"},
		{"plugin through email", []NotificationChannel{{Kind: "plugin:a", NotifyURL: token}, {Kind: NotifyEmail, NotifyURL: "ops@example.com"}}, NotifyGeneric},
		{"new channel", nil, "plugin:a"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db, sm := pluginChannelDB(t, fakePublishers{"a": "key:1", "b": "key:1"})
			for _, c := range tc.steps {
				c.ID, c.Name = "chn_1", "n"
				if err := db.SaveNotificationChannel(ctx, c); err != nil {
					t.Fatalf("save %q: %v", c.Kind, err)
				}
			}
			if n := len(tc.steps); n > 0 && !kindSealsTarget(tc.steps[n-1].Kind) {
				if ok, err := sm.Exists(ctx, NotificationChannelSecretsKey("chn_1"), channelSecretNotifyURL); ok || err != nil {
					t.Fatalf("sealed value left behind: %v, %v", ok, err)
				}
			}
			for _, mask := range masks {
				err := db.SaveNotificationChannel(ctx, NotificationChannel{ID: "chn_1", Name: "n", Kind: tc.to, NotifyURL: mask})
				if !errors.Is(err, ErrChannelCredentialRequired) {
					t.Fatalf("save with %q = %v, want ErrChannelCredentialRequired", mask, err)
				}
			}
			fresh := NotificationChannel{ID: "chn_1", Name: "n", Kind: tc.to, NotifyURL: "https://new.example/fresh"}
			if err := db.SaveNotificationChannel(ctx, fresh); err != nil {
				t.Fatalf("save with a new credential: %v", err)
			}
			got, err := db.GetNotificationChannel(ctx, "chn_1")
			if err != nil {
				t.Fatal(err)
			}
			if got, err := db.RevealNotificationChannel(ctx, *got); err != nil || got.NotifyURL != fresh.NotifyURL {
				t.Fatalf("revealed = %q, %v", got.NotifyURL, err)
			}
		})
	}
}

func TestPluginCredentialOpensOnlyForItsPublisher(t *testing.T) {
	ctx := context.Background()
	publishers := fakePublishers{"chat": "key:a"}
	db, _ := pluginChannelDB(t, publishers)
	c := NotificationChannel{ID: "chn_1", Name: "P", Kind: "plugin:chat", NotifyURL: "tok-secret-1", Enabled: true}
	if err := db.SaveNotificationChannel(ctx, c); err != nil {
		t.Fatal(err)
	}
	stored, err := db.GetNotificationChannel(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	rp := &recordingPlugins{}
	d := NewDeployDispatcher(db, nil, nil, nil, nil).WithPlugins(rp)
	if err := d.SendChannelTest(ctx, *stored); err != nil || rp.secret != "tok-secret-1" {
		t.Fatalf("same publisher = %+v, %v", rp, err)
	}

	publishers["chat"], rp.secret = "key:b", ""
	// Renaming keeps the credential, and with it the old publisher.
	stored.Name = "Renamed"
	if err := db.SaveNotificationChannel(ctx, *stored); err != nil {
		t.Fatal(err)
	}
	rule := Rule{Name: "cpu", ChannelID: c.ID, NotifyKind: c.Kind, NotifyURL: stored.NotifyURL}
	for name, send := range map[string]func() error{
		"channel test": func() error { return d.SendChannelTest(ctx, *stored) },
		"notice":       func() error { return d.SendNotice(ctx, *stored, "x") },
		"rule":         func() error { return d.SendRuleTest(ctx, rule) },
	} {
		if err := send(); !errors.Is(err, ErrPluginCredentialStale) || rp.secret != "" {
			t.Fatalf("%s to another publisher = %v, secret sent %t", name, err, rp.secret != "")
		}
	}

	if err := db.SaveNotificationChannel(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := d.SendChannelTest(ctx, *stored); err != nil || rp.secret != "tok-secret-1" {
		t.Fatalf("after entering it again = %v", err)
	}

	delete(publishers, "chat")
	if err := db.SaveNotificationChannel(ctx, c); !errors.Is(err, ErrPluginNotInstalled) {
		t.Fatalf("save without the plugin = %v", err)
	}
}

func TestOlderPluginChannelsAreBoundOnceAtStartup(t *testing.T) {
	ctx := context.Background()
	publishers := fakePublishers{"chat": "key:a"}
	db, _ := pluginChannelDB(t, publishers)
	db.SetPluginIdentity(nil) // rows saved before bindings existed
	for id, kind := range map[string]NotifyKind{"chn_here": "plugin:chat", "chn_gone": "plugin:gone"} {
		if err := db.SaveNotificationChannel(ctx, NotificationChannel{ID: id, Name: id, Kind: kind, NotifyURL: "tok-secret-1"}); err != nil {
			t.Fatal(err)
		}
	}
	db.SetPluginIdentity(publishers.identity)
	reveal := func(id string, kind NotifyKind) error {
		_, err := db.RevealChannelTarget(ctx, id, kind, MaskedChannelSecret)
		return err
	}
	if err := reveal("chn_here", "plugin:chat"); !errors.Is(err, ErrPluginCredentialStale) {
		t.Fatalf("unbound = %v", err)
	}
	if err := db.BindPluginChannels(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reveal("chn_here", "plugin:chat"); err != nil {
		t.Fatalf("bound at startup = %v", err)
	}

	publishers["chat"], publishers["gone"] = "key:b", "key:b"
	if err := db.BindPluginChannels(ctx); err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[string]NotifyKind{"chn_here": "plugin:chat", "chn_gone": "plugin:gone"} {
		if err := reveal(id, kind); !errors.Is(err, ErrPluginCredentialStale) {
			t.Fatalf("%s after a restart with another publisher = %v", id, err)
		}
	}
}
