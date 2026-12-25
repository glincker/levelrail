package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// AppEmailEnvStore is what AppEmailEnv reads. *store.DB satisfies it.
type AppEmailEnvStore interface {
	appSMTPSource
	GetAppEmailAttachment(ctx context.Context, appName string) (store.AppEmailAttachment, error)
}

// AppEmailEnv returns a lookup of the mail env of an app's attached sending provider, nil when none is attached.
func AppEmailEnv(src AppEmailEnvStore, secrets appSMTPSecrets) func(context.Context, string) (map[string]string, error) {
	// ref: 3aae52a7c1fb
	return func(ctx context.Context, app string) (map[string]string, error) {
		a, err := src.GetAppEmailAttachment(ctx, app)
		if errors.Is(err, store.ErrAppEmailNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read email attachment: %w", err)
		}
		if secrets == nil {
			return nil, errors.New("an attached email provider needs secrets, which are not configured")
		}
		conn, err := resolveAppSMTP(ctx, src, secrets, a.ProviderID, a.From)
		if err != nil {
			return nil, fmt.Errorf("attached email provider: %w", err)
		}
		if len(a.EnvMap) == 0 {
			return conn.env(), nil
		}
		p, err := src.GetEmailProvider(ctx, a.ProviderID)
		if err != nil {
			return nil, fmt.Errorf("attached email provider: %w", err)
		}
		return mappedAppEmailEnv(a, conn, p.TLSMode), nil
	}
}

// mappedAppEmailEnv fills the app's own variable names. Every value that holds the
// password, also inside a URL, is registered so logs and output hide it.
func mappedAppEmailEnv(a store.AppEmailAttachment, conn appSMTP, tlsMode string) map[string]string {
	env := catalog.RenderMailEnv(a.EnvMap, catalog.MailConn{
		Host: conn.Host, Port: conn.Port, Username: conn.Username, Password: conn.Password, From: conn.From, TLSMode: tlsMode,
	})
	if conn.Password == "" {
		return env
	}
	ns := secretmask.RefNamespace(a.AppName)
	for name, tpl := range a.EnvMap {
		if v := env[name]; v != "" && catalog.MailValueIsSecret(tpl) {
			secretmask.AddNamed(ns, name, v)
		}
	}
	return env
}

// attachedEnvNames lists the env vars an attachment injects.
func attachedEnvNames(envMap map[string]string) []string {
	if len(envMap) == 0 {
		return appSMTPEnvNames
	}
	return catalog.MailEnvNames(envMap)
}

// The env var names an attached provider supplies.
const (
	envSMTPHost     = "SMTP_HOST"
	envSMTPPort     = "SMTP_PORT"
	envSMTPUsername = "SMTP_USERNAME"
	envSMTPPassword = "SMTP_PASSWORD" //nolint:gosec // an env var name, not a credential
	envSMTPFrom     = "SMTP_FROM"
)

// appSMTPEnvNames lists the env vars an attachment without a variable map injects.
var appSMTPEnvNames = []string{envSMTPHost, envSMTPPort, envSMTPUsername, envSMTPPassword, envSMTPFrom}

const smtpSubmissionPort = 587

// errAppSMTPUnsupported marks a provider that cannot be used by apps over SMTP.
var errAppSMTPUnsupported = errors.New("this provider cannot be used over SMTP")

// errAppSMTPIncomplete marks a provider with a setting or credential still missing.
var errAppSMTPIncomplete = errors.New("this provider is missing a setting or credential")

// SMTP is one app's resolved connection.
type appSMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

// env returns the connection as the standard env vars.
func (s appSMTP) env() map[string]string {
	return map[string]string{
		envSMTPHost: s.Host, envSMTPPort: strconv.Itoa(s.Port), envSMTPUsername: s.Username,
		envSMTPPassword: s.Password, envSMTPFrom: s.From,
	}
}

// addr is host:port.
func (s appSMTP) addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }

// appSMTPSecrets reads provider credentials; *secrets.Manager satisfies it.
type appSMTPSecrets interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// appSMTPSource is the store surface Resolve needs.
type appSMTPSource interface {
	GetEmailProvider(ctx context.Context, id string) (store.EmailProvider, error)
	GetEmailSettings(ctx context.Context) (store.EmailSettings, error)
}

// Resolve builds the connection for provider id; from overrides the sender address when set.
func resolveAppSMTP(ctx context.Context, src appSMTPSource, secrets appSMTPSecrets, id, from string) (appSMTP, error) {
	p, err := src.GetEmailProvider(ctx, id)
	if err != nil {
		return appSMTP{}, fmt.Errorf("email provider %q: %w", id, err)
	}
	secret := func(key string) (string, error) {
		svc := store.EmailProviderSecretsKey(p.Role, p.ID)
		ok, err := secrets.Exists(ctx, svc, key)
		if err != nil || !ok {
			return "", err
		}
		return secrets.Resolve(ctx, svc, key)
	}
	out, err := appSMTPFor(p, secret)
	if err != nil {
		return appSMTP{}, err
	}
	// The SES password is derived from the stored key, so reading the secret did not register it.
	secretmask.Add(out.Password)
	if from != "" {
		out.From = from
	}
	if out.From == "" {
		shared, err := src.GetEmailSettings(ctx)
		if err != nil {
			return appSMTP{}, fmt.Errorf("email settings: %w", err)
		}
		out.From = shared.FromAddress
	}
	if out.Host == "" || out.Port == 0 || out.From == "" {
		return appSMTP{}, fmt.Errorf("%w: host, port and sender address are required", errAppSMTPIncomplete)
	}
	return out, nil
}

// checkAppSMTP reports whether p's backend can serve apps, without reading credentials.
func checkAppSMTP(p store.EmailProvider) error {
	switch p.Backend {
	case store.EmailBackendMailgun:
		return fmt.Errorf("%w: a Mailgun API key does not work over SMTP, connect Mailgun as an SMTP server with smtp.mailgun.org and its SMTP credentials", errAppSMTPUnsupported)
	case store.EmailBackendSMTP, store.EmailBackendSESSMTP, store.EmailBackendSES,
		store.EmailBackendResend, store.EmailBackendPostmark, store.EmailBackendSendGrid:
		return nil
	}
	return errAppSMTPUnsupported
}

func appSMTPFor(p store.EmailProvider, secret func(string) (string, error)) (appSMTP, error) {
	if err := checkAppSMTP(p); err != nil {
		return appSMTP{}, err
	}
	need := func(key string) (string, error) {
		v, err := secret(key)
		if err != nil {
			return "", fmt.Errorf("read provider credential: %w", err)
		}
		if v == "" {
			return "", fmt.Errorf("%w: no credential is stored", errAppSMTPIncomplete)
		}
		return v, nil
	}
	switch p.Backend {
	case store.EmailBackendSMTP:
		out := appSMTP{Host: p.SMTPHost, Port: p.SMTPPort, Username: p.SMTPUsername, From: p.SMTPFrom}
		if p.SMTPUsername == "" {
			return out, nil // an unauthenticated relay
		}
		password, err := need(store.EmailSecretSMTPPassword)
		out.Password = password
		return out, err
	case store.EmailBackendSESSMTP:
		host, err := email.SESSMTPHost(p.SESRegion)
		if err != nil {
			return appSMTP{}, err
		}
		port := p.SESSMTPPort
		if port == 0 {
			port = smtpSubmissionPort
		}
		password, err := need(store.EmailSecretSESSMTPPassword)
		return appSMTP{Host: host, Port: port, Username: p.SESSMTPUsername, Password: password, From: p.SESFrom}, err
	case store.EmailBackendSES:
		host, err := email.SESSMTPHost(p.SESRegion)
		if err != nil {
			return appSMTP{}, err
		}
		key, err := need(store.EmailSecretSESSecretKey)
		if err != nil {
			return appSMTP{}, err
		}
		return appSMTP{Host: host, Port: smtpSubmissionPort, Username: p.SESAccessKeyID, Password: sesSMTPPassword(key, p.SESRegion), From: p.SESFrom}, nil
	case store.EmailBackendResend:
		key, err := need(store.EmailSecretResendAPIKey)
		return appSMTP{Host: "smtp.resend.com", Port: smtpSubmissionPort, Username: "resend", Password: key, From: p.ResendFrom}, err
	case store.EmailBackendPostmark:
		token, err := need(store.EmailSecretPostmarkToken)
		return appSMTP{Host: "smtp.postmarkapp.com", Port: smtpSubmissionPort, Username: token, Password: token}, err
	default: // sendgrid, per checkAppSMTP
		key, err := need(store.EmailSecretSendGridAPIKey)
		return appSMTP{Host: "smtp.sendgrid.net", Port: smtpSubmissionPort, Username: "apikey", Password: key}, err
	}
}

// sesSMTPPassword derives the SES SMTP password from an IAM secret key, using AWS's published SigV4 recipe.
func sesSMTPPassword(secretKey, region string) string {
	sig := []byte("AWS4" + secretKey)
	for _, msg := range []string{"11111111", region, "ses", "aws4_request", "SendRawEmail"} {
		mac := hmac.New(sha256.New, sig)
		_, _ = mac.Write([]byte(msg))
		sig = mac.Sum(nil)
	}
	return base64.StdEncoding.EncodeToString(append([]byte{0x04}, sig...))
}
