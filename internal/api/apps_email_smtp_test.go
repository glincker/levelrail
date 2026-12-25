package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

type fakeSMTPSource struct{ p store.EmailProvider }

func (f fakeSMTPSource) GetEmailProvider(context.Context, string) (store.EmailProvider, error) {
	return f.p, nil
}

func (f fakeSMTPSource) GetEmailSettings(context.Context) (store.EmailSettings, error) {
	return store.EmailSettings{FromAddress: "shared@example.com"}, nil
}

type fakeSMTPSecrets map[string]string

func (f fakeSMTPSecrets) Exists(_ context.Context, _, key string) (bool, error) {
	_, ok := f[key]
	return ok, nil
}

func (f fakeSMTPSecrets) Resolve(_ context.Context, _, key string) (string, error) {
	return f[key], nil
}

func TestResolveAppSMTP(t *testing.T) {
	secrets := fakeSMTPSecrets{
		store.EmailSecretResendAPIKey: "re_x", store.EmailSecretPostmarkToken: "pm_x",
		store.EmailSecretSMTPPassword: "pw", store.EmailSecretSESSecretKey: "iam",
	}
	tests := []struct {
		name    string
		p       store.EmailProvider
		from    string
		want    appSMTP
		wantErr error
	}{
		{name: "resend", p: store.EmailProvider{Backend: "resend", ResendFrom: "a@b.co"}, want: appSMTP{"smtp.resend.com", 587, "resend", "re_x", "a@b.co"}},
		{name: "postmark shared sender", p: store.EmailProvider{Backend: "postmark"}, want: appSMTP{"smtp.postmarkapp.com", 587, "pm_x", "pm_x", "shared@example.com"}},
		{name: "smtp from override", p: store.EmailProvider{Backend: "smtp", SMTPHost: "smtp-relay.brevo.com", SMTPPort: 587, SMTPUsername: "u", SMTPFrom: "a@b.co"}, from: "o@b.co", want: appSMTP{"smtp-relay.brevo.com", 587, "u", "pw", "o@b.co"}},
		{name: "mailgun api", p: store.EmailProvider{Backend: "mailgun"}, wantErr: errAppSMTPUnsupported},
		{name: "no credential", p: store.EmailProvider{Backend: "sendgrid"}, wantErr: errAppSMTPIncomplete},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveAppSMTP(context.Background(), fakeSMTPSource{tt.p}, secrets, "p", tt.from)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
	ses := store.EmailProvider{Backend: "ses", SESRegion: "us-east-1", SESAccessKeyID: "AKIA", SESFrom: "a@b.co"}
	got, err := resolveAppSMTP(context.Background(), fakeSMTPSource{ses}, secrets, "p", "")
	if err != nil || got.Username != "AKIA" || got.Password == "iam" || len(got.Password) != 44 {
		t.Fatalf("ses: got user %q err %v", got.Username, err)
	}
}

type fakeAttachedSMTP struct{ fakeSMTPSource }

func (f fakeAttachedSMTP) GetAppEmailAttachment(_ context.Context, app string) (store.AppEmailAttachment, error) {
	return store.AppEmailAttachment{AppName: app, ProviderID: "p"}, nil
}

func TestAppEmailEnv_MasksTheDerivedSESPassword(t *testing.T) {
	src := fakeAttachedSMTP{fakeSMTPSource{store.EmailProvider{Backend: "ses", SESRegion: "eu-west-1", SESAccessKeyID: "AKIA", SESFrom: "a@b.co"}}}
	env, err := AppEmailEnv(src, fakeSMTPSecrets{store.EmailSecretSESSecretKey: "only-this-test-key"})(context.Background(), "web")
	if err != nil || env[envSMTPPassword] == "" {
		t.Fatalf("password set = %v, err %v", env[envSMTPPassword] != "", err)
	}
	if strings.Contains(secretmask.Mask("login "+env[envSMTPPassword]), env[envSMTPPassword]) {
		t.Error("the derived SMTP password is readable in output")
	}
}
