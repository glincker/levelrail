package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestCatchPreviewMail_ReplacesEveryMailSource(t *testing.T) {
	env := catchPreviewMailEnv(map[string]spec.EnvVar{
		"SMTP_PASSWORD":          {Secret: true},
		"NEXT_PRIVATE_SMTP_HOST": {Value: "smtp.real.example"},
		"KEEP":                   {Value: "yes"},
		"smtp_address":           {Value: "smtp.real.example"},
		"APP_MAILER_DSN":         {Value: "ses://real"},
		"TRANSPORT":              {Value: "SMTPS://u@smtp.real.example"},
	}, map[string]string{"billing_mail_host": "smtp.real.example", "NOTIFY": "smtp://smtp.real.example"})
	for name, want := range map[string]string{
		"smtp_address": previewMailKey, "APP_MAILER_DSN": previewMailURL, "TRANSPORT": previewMailURL,
		"billing_mail_host": previewMailKey, "NOTIFY": previewMailURL, "EMAIL_SERVER": previewMailURL,
		"EMAIL_SERVER_HOST": previewMailKey, "SPRING_MAIL_HOST": previewMailKey, "MAIL_SERVER": previewMailKey,
		"SMTP_LOGIN": previewMailLogin, "MAIL_PASS": previewMailLogin, "EMAIL_PASS": previewMailLogin,
	} {
		if env[name].Value != want {
			t.Errorf("%s = %q, want %q", name, env[name].Value, want)
		}
	}
	uncaught := previewMailUncaught(map[string]string{"SMTP_RELAY_HOSTNAME": "", "MAILSERVER_URL": "", "MAIL_FROM_ADDRESS": "", "SMTP_HOST": "", "API_URL": "", "RELAY": "primary=smtp://smtp.real.example"})
	if !slices.Equal(uncaught, []string{"MAILSERVER_URL", "RELAY", "SMTP_RELAY_HOSTNAME"}) {
		t.Errorf("uncaught = %v", uncaught)
	}
	if env["SMTP_PASSWORD"].Secret || env["NEXT_PRIVATE_SMTP_HOST"].Value != previewMailKey || env["EMAIL_HOST"].Value != previewMailKey || env["KEEP"].Value != "yes" {
		t.Fatalf("env = %+v", env)
	}

	svc := store.DesiredService{
		Env:         map[string]string{"SMTP_HOST": "smtp.real.example"},
		SecretEnv:   []store.SecretEnvRef{{Name: "SMTP_PASSWORD"}, {Name: "API_KEY"}},
		DatabaseEnv: map[string]store.DatabaseEnvRef{"SMTP_URL": {}},
	}
	catchPreviewMailService(&svc, nil)
	if svc.Env["SMTP_HOST"] != previewMailKey || len(svc.SecretEnv) != 1 || svc.SecretEnv[0].Name != "API_KEY" || len(svc.DatabaseEnv) != 0 {
		t.Fatalf("service = %+v", svc)
	}

	for name, want := range map[string]bool{"RESEND_API_KEY": true, "SENDGRID_TOKEN": true, "SES_REGION": true, "SESSION_SECRET": false, "SMTP_PASSWORD": false} {
		if isMailProviderKey(name) != want {
			t.Errorf("isMailProviderKey(%q) = %v, want %v", name, !want, want)
		}
	}
}

func TestPreviewMailCatch_DeployRedeployAndTeardown(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	ctx := context.Background()
	s := store.DefaultPreviewAppSettings("web")
	s.GateBasicAuth, s.CatchMail = false, true
	if err := db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	const name = "web-pr-42-" + previewMailKey

	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("webhook status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := builder.calls[0].Service.Env["SMTP_HOST"].Value; got != previewMailKey {
		t.Fatalf("SMTP_HOST of the deployed preview = %q", got)
	}
	mail, err := db.GetDesiredService(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if mail.Image != previewMailImage || mail.AppID != "web-pr-42" || mail.BindAddress != store.DefaultBindAddress || mail.Resources.MemoryBytes == 0 {
		t.Fatalf("mail service = %+v", mail)
	}
	if got, err := db.NameCollisions(ctx); err != nil || len(got) != 0 {
		t.Fatalf("a preview and its own mail catcher reported as a name clash: %v, %v", got, err)
	}
	// Without a master key the gate cannot be applied, so the inbox gets no public address.
	if rt.secrets == nil && len(mail.Domains) != 0 {
		t.Fatalf("ungated inbox got domains %v", mail.Domains)
	}

	s.CatchMail = false
	if err := db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("synchronize", 42, "sha2", "main")); rec.Code != http.StatusOK {
		t.Fatalf("redeploy status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, ok := builder.calls[len(builder.calls)-1].Service.Env["SMTP_HOST"]; ok {
		t.Fatal("switch off must leave mail variables alone")
	}
	if _, err := db.GetDesiredService(ctx, name); err == nil {
		t.Fatal("mail catcher still exists after the switch was turned off")
	}

	s.CatchMail = true
	if err := db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("synchronize", 42, "sha3", "main")); rec.Code != http.StatusOK {
		t.Fatalf("redeploy status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("closed", 42, "sha3", "main")); rec.Code != http.StatusOK {
		t.Fatalf("close status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, name); err == nil {
		t.Fatal("mail catcher survived the preview teardown")
	}
}

func TestPreviewMailCatch_NeverReplacesAnExistingService(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedApp(t, db, "web-pr-1-"+previewMailKey)

	notes := rt.ensurePreviewMail(ctx, "web", "web-pr-1", "", store.PreviewAppSettings{CatchMail: true})

	svc, err := db.GetDesiredService(ctx, "web-pr-1-"+previewMailKey)
	if err != nil || svc.Image == previewMailImage || len(notes) != 1 {
		t.Fatalf("existing service was touched: svc = %+v, err = %v, notes = %v", svc, err, notes)
	}
}

func TestPreviewMailCatch_InboxStaysGatedWhenThePreviewGateIsOff(t *testing.T) {
	f, logs := unconfiguredGateFixture(t)
	f.rt.domainBasicAuthSecrets = f.rt.secrets.(*secrets.Manager)
	ctx := context.Background()
	s := store.DefaultPreviewAppSettings("web")
	s.CatchMail = true
	if err := f.db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	f.send("opened", 9, "sha1")
	mail, err := f.db.GetDesiredService(ctx, "web-pr-9-"+previewMailKey)
	if err != nil || len(mail.Domains) != 1 {
		t.Fatalf("mail = %+v, err = %v\n%s", mail, err, logs)
	}
	inbox := mail.Domains[0]
	if _, gated, err := f.db.GetDomainBasicAuth(ctx, inbox); err != nil || !gated {
		t.Fatalf("inbox %s gated = %v, err = %v", inbox, gated, err)
	}
	s.GateBasicAuth = false
	if err := f.db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	// The route guard must still cover the inbox, or ingress could route it with no password.
	if required, err := f.rt.PreviewGateRequiredServices(ctx); err != nil || !slices.Contains(required, mail.Name) {
		t.Fatalf("required = %v, err = %v", required, err)
	}
	if _, _, err := f.rt.removePreviewPasswordGates(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if _, gated, _ := f.db.GetDomainBasicAuth(ctx, inbox); !gated {
		t.Fatal("turning the preview gate off opened the mail inbox")
	}
	f.send("closed", 9, "sha1")
	if _, gated, _ := f.db.GetDomainBasicAuth(ctx, inbox); gated {
		t.Fatal("teardown left the inbox gate behind")
	}
}

type unreadableProjectEnv struct{ ProjectStore }

func (unreadableProjectEnv) ListProjectEnvVars(context.Context, string) (map[string]string, error) {
	return nil, errors.New("disk read failed")
}

func TestPreviewMailCatch_SharedEnvIsReplacedAndUnreadableFailsTheDeploy(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	s := store.DefaultPreviewAppSettings("web")
	s.CatchMail = true
	if err := db.SavePreviewAppSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetProjectEnvVars(ctx, "p1", map[string]string{"ALERTS": "smtp://smtp.real.example"}); err != nil {
		t.Fatal(err)
	}
	mail, err := rt.previewMailFor(ctx, "web", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if got := catchPreviewMailEnv(nil, mail.shared)["ALERTS"].Value; got != previewMailURL {
		t.Fatalf("shared ALERTS = %q", got)
	}

	rt.projects = unreadableProjectEnv{rt.projects}
	if _, err := rt.previewMailFor(ctx, "web", "p1"); err == nil {
		t.Fatal("unreadable shared env must fail the deploy")
	}
}

func TestPreviewMailCatch_MigrateCheckSkipsOnlyTheCatcherValue(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedApp(t, db, "web")
	vars := previewEnvVars{Policy: store.PreviewAppSettings{MigrateCommand: "migrate"}}
	for value, ok := range map[string]bool{previewMailURL: true, "smtp://smtp.real.example": false} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-1", Image: "x:1", Port: 80, Env: map[string]string{"MAILER_DSN": value}}); err != nil {
			t.Fatal(err)
		}
		if err := rt.checkPreviewMigrateEnv(ctx, "web", "web-pr-1", store.GitSource{}, vars); (err == nil) != ok {
			t.Errorf("MAILER_DSN=%s: err = %v", value, err)
		}
	}
}

func TestPreviewMailCatch_ComposeGeneratedSecretsDoNotOverride(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.composeSecrets = secrets.NewManager(db, mk)
	writeRepo(t, repo, "compose.yml", "services:\n  web:\n    image: nginx:1.27\n    environment:\n      SMTP_PASSWORD: ${SERVICE_PASSWORD_X}\n      APP_SMTP_PASSWORD: ${SERVICE_PASSWORD_X}\n")
	gs := connectStack(t, rt, db, cookie)
	enableStackPreviews(t, db, &gs)
	if err := db.SavePreviewAppSettings(ctx, store.PreviewAppSettings{AppName: "stack", OnLimit: store.PreviewOnLimitEvictOldest, CatchMail: true}); err != nil {
		t.Fatal(err)
	}
	rt.builder = &sequencedBuilder{db: db}

	if status, msg := stackPullRequest(t, rt, gs, "opened"); status != http.StatusOK {
		t.Fatalf("open = %d %q", status, msg)
	}
	web, err := db.GetDesiredService(ctx, "stack-pr-7-web")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SMTP_PASSWORD", "APP_SMTP_PASSWORD"} {
		if web.Env[name] != previewMailLogin || slices.Contains(store.SecretEnvNames(web.SecretEnv), name) {
			t.Errorf("%s = %q, secret refs = %+v", name, web.Env[name], web.SecretEnv)
		}
	}
}
