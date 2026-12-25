package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"strings"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// mailCertSubmission reads the private address of the mail app and the certificate it proves there.
func (rt *Router) mailCertSubmission(ctx context.Context, app string, port int) (addr, sha string, err error) {
	// ref: 075b5f39dec8
	if rt.mail.cert.submission != nil {
		return rt.mail.cert.submission(ctx, app, port)
	}
	// Only the container this server runs itself, on the network of its own app, is asked.
	addr, err = rt.sysEmailSubmission(ctx, app, port)
	if err != nil {
		return "", "", err
	}
	pctx, cancel := context.WithTimeout(ctx, sysEmailProbeWindow)
	defer cancel()
	sha, err = email.FetchSMTPCertSHA256(pctx, addr)
	return addr, sha, err
}

// followSystemMail moves the pinned certificate and the address of system mail to what the mail server uses now.
// It accepts only the certificate installed by this server or the one already pinned, and never removes a pin.
// When system mail is stuck it returns its mail domain, else "". done is false when a later look can still finish it.
func (rt *Router) followSystemMail(ctx context.Context, app, installedSHA string) (stuck string, done bool) {
	if rt.mail.demo != nil || rt.emailSecrets == nil || rt.emailSettings == nil {
		return "", true
	}
	warn := func(msg string, err error) (string, bool) {
		rt.logger.Warn("api: mail cert: "+msg, slog.String("name", app), slog.String("error", err.Error()))
		return stuck, false
	}
	rt.mail.sysEmail.mu.Lock()
	defer rt.mail.sysEmail.mu.Unlock()
	st, err := rt.loadSysEmailState(ctx)
	if err != nil {
		return warn("read system mail state failed", err)
	}
	if !st.Enabled || st.Service != app {
		return "", true
	}
	current, active, err := rt.sysEmailCurrent(ctx, st)
	if err != nil {
		return warn("read email settings failed", err)
	}
	key := store.EmailSettingsSecretsKey()
	oldPin, err := rt.emailSecrets.Resolve(ctx, key, store.EmailSecretSMTPTLSPin)
	if err != nil && !errors.Is(err, secrets.ErrValueNotFound) {
		return warn("read the pinned certificate failed", err)
	}
	pinAddr, _, _ := strings.Cut(strings.TrimSpace(oldPin), " ")
	pinned := email.PinFor(oldPin, pinAddr)
	if pinned == "" {
		// Without a pin of our own there is nothing to follow; enabling system mail sets one.
		return "", true
	}
	// Pin, settings and state are written one after the other, so a stop in between leaves the pin ahead of the state.
	atPin := st
	atPin.Addr = pinAddr
	if !active && !sysEmailActive(current, atPin) {
		return "", true
	}
	if pinAddr != st.Addr {
		stuck = st.Domain
	}
	addr, sha, err := rt.mailCertSubmission(ctx, app, sysEmailPort(st.Addr))
	if err != nil {
		return warn("submission address not readable", err)
	}
	if sha != pinned && (installedSHA == "" || sha != installedSHA) {
		return st.Domain, true
	}
	if sha == pinned && addr == pinAddr && addr == st.Addr && sha == st.CertSHA256 {
		return "", true
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return warn("submission address not readable", err)
	}
	next, nextState := current, st
	next.SMTPHost = host
	nextState.Addr, nextState.CertSHA256 = addr, sha
	wctx := context.WithoutCancel(ctx)
	err = rt.emailSecrets.SetValue(wctx, key, store.EmailSecretSMTPTLSPin, email.FormatPin(addr, sha))
	if err == nil && next.SMTPHost != current.SMTPHost {
		err = rt.applyEmailSettings(wctx, next)
	}
	if err == nil {
		err = rt.saveSysEmailState(wctx, nextState)
	}
	if err != nil {
		// Address and pin belong together, so a half done change goes back as a whole.
		back := rt.emailSecrets.SetValue(wctx, key, store.EmailSecretSMTPTLSPin, oldPin)
		if next.SMTPHost != current.SMTPHost {
			back = errors.Join(back, rt.applyEmailSettings(wctx, current))
		}
		rt.logger.Error("api: mail cert: system mail not updated", slog.String("name", app), slog.String("error", errors.Join(err, back).Error()))
		return st.Domain, false
	}
	detail := map[string]any{"app": app, "sha256": sha, "previous_sha256": pinned, "address_changed": addr != st.Addr}
	rt.auditMailCertSystem(ctx, "mail.cert.system_mail_followed", detail)
	return "", true
}

// mailCertServesSystemMail reports whether system mail goes through app.
func (rt *Router) mailCertServesSystemMail(ctx context.Context, app string) bool {
	if rt.mail.demo != nil || rt.emailSecrets == nil {
		return false
	}
	raw, err := rt.emailSecrets.Resolve(ctx, sysEmailSecretsNS, sysEmailStateKey)
	if err != nil {
		return false
	}
	var st sysEmailState
	return json.Unmarshal([]byte(raw), &st) == nil && st.Enabled && st.Service == app
}
