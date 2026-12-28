package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wellknown"
)

const (
	kindSecurityTxtExpiry = "security_txt_expiry"

	envSecurityTxtWarnDays     = "LEVELRAIL_SECURITY_TXT_WARN_DAYS"
	defaultSecurityTxtWarnDays = 30
)

type wellKnownFileLister interface {
	ListAllWellKnownFiles(ctx context.Context) ([]store.WellKnownFile, error)
}

// wellKnownExpiryAttentionItems warns about a security.txt: its Expires is only checked on save.
func (rt *Router) wellKnownExpiryAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: d30d39bb9d2f
	lister, ok := rt.domainWellKnown.(wellKnownFileLister)
	if !ok || rt.domains == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	files, err := lister.ListAllWellKnownFiles(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list well-known files failed", slog.String("error", err.Error()))
		return nil
	}
	if !slices.ContainsFunc(files, func(f store.WellKnownFile) bool { return f.Kind == wellknown.KindSecurityTxt }) {
		return nil
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: domain owners failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: security.txt visibility failed", slog.String("error", err.Error()))
		return nil
	}
	lead := time.Duration(envInt(envSecurityTxtWarnDays, defaultSecurityTxtWarnDays)) * 24 * time.Hour
	var items []attention.Item
	for _, f := range files {
		// A file left behind on a removed domain is not served.
		if f.Kind != wellknown.KindSecurityTxt || !canSee(f.App) || !slices.Contains(owners[strings.ToLower(f.Domain)], f.App) {
			continue
		}
		status, at := wellknown.ExpiryStatus(f.Content, now, lead)
		if status == "" {
			continue
		}
		verb := "expires"
		if status == wellknown.StatusExpired {
			verb = "expired"
		}
		date := at.UTC().Format(time.DateOnly)
		it := feedItem(attention.Warning, kindSecurityTxtExpiry, f.Domain, "security.txt "+verb+" on "+date+".",
			map[string]string{"app": f.App, "date": date})
		it.Title = "security.txt of " + f.Domain + " " + verb + " on " + date
		it.Action = "Open the domain and save the file with a later Expires date"
		it.Link = "/domains/" + url.PathEscape(f.Domain)
		it.Class = attention.ClassRecommendation
		items = append(items, it)
	}
	return items
}
