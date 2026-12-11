package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

func TestLoadBetaFeatures_MailModule(t *testing.T) {
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	off := false
	cases := []struct {
		name   string
		env    string
		stored *bool
		server bool
		image  string
		want   bool
	}{
		{name: "off by default"},
		{name: "env seeds on", env: "mail", want: true},
		{name: "upgrade keeps an installed server on", server: true, want: true},
		{name: "stored off beats server", stored: &off, server: true},
		{name: "stored off beats env without a server", env: "mail", stored: &off},
		{name: "off saved while env forced it on is repaired", env: "mail", stored: &off, server: true, want: true},
		{name: "digest pinned server counts", server: true, image: "r.xmox.nl/mox@sha256:abc", want: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			t.Setenv("APP_EXPERIMENTAL", c.env)
			experimental.Reset()
			_, db := newTestRouter(t)
			if c.server {
				svc := store.DesiredService{Name: "mail", Image: "i:1", Port: mailWebPort, TemplateID: mailTemplateID}
				if c.image != "" {
					svc.Image, svc.TemplateID = c.image, ""
				}
				if err := db.SaveDesiredService(ctx, svc); err != nil {
					t.Fatal(err)
				}
			}
			if c.stored != nil {
				if err := db.SetBetaFeature(ctx, "mail", *c.stored, "admin", time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if err := LoadBetaFeatures(ctx, db); err != nil {
				t.Fatal(err)
			}
			if got := experimental.Enabled(experimental.Mail); got != c.want {
				t.Fatalf("mail enabled = %v, want %v", got, c.want)
			}
		})
	}
}

func TestMailQueue_RunsOnlyWhileModuleOn(t *testing.T) {
	experimental.Set()
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	rt, _ := newTestRouter(t)
	rt.StartMailQueue(t.Context())
	if rt.mail.queueStop != nil {
		t.Fatal("mail queue started while the module is off")
	}
	for _, on := range []bool{true, false} {
		experimental.SetRuntime(experimental.Mail, on)
		rt.syncMailQueue()
		if got := rt.mail.queueStop != nil; got != on {
			t.Fatalf("queue running = %v, want %v", got, on)
		}
	}
}
