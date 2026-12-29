package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestSearch_FindsRuntimeSettingsByKeyAndTitle(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ref := "setting:runtime:" + runtimesettings.KeyHeartbeatJobAttempts

	for _, q := range []string{runtimesettings.KeyHeartbeatJobAttempts, "job ping attempts"} {
		if got := searchRefsAs(t, rt, cookie, q); !slices.Contains(got, ref) {
			t.Errorf("search %q lacks %q: %v", q, ref, got)
		}
	}
}

func TestRuntimeSettingSearchDocs(t *testing.T) {
	docs := runtimeSettingSearchDocs()
	defs := runtimesettings.Definitions()
	if len(docs) != len(defs) {
		t.Fatalf("docs = %d, want one per definition (%d)", len(docs), len(defs))
	}
	for i, d := range docs {
		if err := d.Validate(); err != nil {
			t.Errorf("%s: %v", d.Ref, err)
		}
		if !strings.HasPrefix(d.Href, runtimeSettingsPage+"?q=") {
			t.Errorf("%s: href %q", d.Ref, d.Href)
		}
		if defs[i].Sensitive && defs[i].Description != "" && strings.Contains(d.Body, defs[i].Description) {
			t.Errorf("%s: sensitive setting indexes more than its name", d.Ref)
		}
	}
}
