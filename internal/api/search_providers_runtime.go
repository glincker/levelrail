package api

import (
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/search"
)

const runtimeSettingsPage = "/settings/security-runtime"

// runtimeSettingSearchDocs indexes registry metadata only, never a default or a current value.
func runtimeSettingSearchDocs() []search.Doc {
	// ref: 68f672523681
	defs := runtimesettings.Definitions()
	out := make([]search.Doc, 0, len(defs))
	for _, d := range defs {
		title, desc := d.Title, d.Description
		if title == "" {
			title = d.Key
		}
		if d.Sensitive {
			desc = ""
		}
		ref := "setting:runtime:" + d.Key
		out = append(out, search.Doc{
			Ref: ref, Kind: search.KindSetting, Title: title,
			Body:   strings.TrimSpace(strings.Join([]string{desc, d.Key, string(d.Category)}, " ")),
			Prefix: searchPrefixGlobal, Name: ref, Ability: AbilityRead,
			Href: runtimeSettingsPage + "?q=" + url.QueryEscape(d.Key),
		})
	}
	return out
}
