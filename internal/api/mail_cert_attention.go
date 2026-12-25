package api

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// mailCertAttentionItems reads what the last certificate check saw; it probes nothing itself.
func (rt *Router) mailCertAttentionItems(r *http.Request, now time.Time) []attention.Item {
	// ref: 0e4c5093147e
	if rt.mail.demo != nil || !experimental.Enabled(experimental.Mail) {
		return nil
	}
	w := &rt.mail.cert
	w.mu.Lock()
	seen := maps.Clone(w.seen)
	w.mu.Unlock()
	warnDays, urgentDays := 0, 0
	if len(seen) > 0 {
		warnDays = rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyMailCertWarn)
		urgentDays = rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyMailCertUrgent)
	}
	var out []attention.Item
	for _, app := range slices.Sorted(maps.Keys(seen)) {
		if denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{appRef(app)}); err != nil || denied != nil {
			continue
		}
		if it, ok := seen[app].item(app, now, warnDays, urgentDays); ok {
			out = append(out, it)
		}
	}
	return out
}

// item is the one most useful thing to say about the certificate of app.
func (s mailCertSeen) item(app string, now time.Time, warnDays, urgentDays int) (attention.Item, bool) {
	days := s.info.DaysLeft(now)
	severity := attention.Warning
	if s.served && days < urgentDays {
		severity = attention.Critical
	}
	entry := func(kind, title, detail, action, command string) (attention.Item, bool) {
		it := feedItem(severity, kind, app, detail, map[string]string{"name": app, "count": strconv.Itoa(max(days, 0))})
		it.Title, it.Action, it.Link = title, action, "/mail"
		it.Command = attention.ClientCommand + " " + command
		return it, true
	}
	status, obtain := "mail cert status --app "+attention.ShellArg(app), "mail cert obtain --app "+attention.ShellArg(app)
	ends := "It ends on " + s.info.NotAfter.Format("2 January 2006") + "."
	switch {
	case s.st.FailureCode != "" && (s.st.AutoRenew || s.st.FailureCode == mailCertFailRollback):
		t := mailCertFailTexts[s.st.FailureCode]
		detail := t.what
		if s.served && !s.info.SelfSigned {
			detail += " " + ends
		}
		return entry(attention.KindMailCertFailed, "The certificate of mail server "+app+" was not renewed", detail, t.next, status)
	case s.stuckMail != "":
		return entry(attention.KindMailCertFailed, "System mail does not trust the certificate of mail server "+app,
			"The certificate was changed outside this server, so alerts and password resets are not sent.", "Turn system mail on again to trust the new certificate", "mail system-email enable "+attention.ShellArg(s.stuckMail))
	case !s.served:
		return attention.Item{}, false
	case s.info.SelfSigned && s.public:
		return entry(attention.KindMailCertUntrusted, "Mail server "+app+" shows a certificate nobody trusts",
			"Its mail ports are public, but the certificate is self-signed, so mail apps warn or refuse to connect.", "Use a free certificate", obtain)
	case !now.Before(s.info.NotAfter):
		return entry(attention.KindMailCertEnding, "The certificate of mail server "+app+" has ended",
			"Mail apps and other servers refuse it now.", "Use a free certificate or upload a new one", obtain)
	case !s.info.SelfSigned && days < warnDays:
		detail, action := ends+" It is not renewed by itself.", "Use a free certificate or upload a new one"
		if s.st.AutoRenew {
			detail, action = ends+" The renewed one is not installed yet.", "Check the certificate and the restart window"
			obtain = status
		}
		return entry(attention.KindMailCertEnding, "The certificate of mail server "+app+" ends soon", detail, action, obtain)
	}
	return attention.Item{}, false
}
