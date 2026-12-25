package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestTeamInvites_EmailQueuedWithFragmentLink(t *testing.T) {
	f := newTeamFixture(t)
	sender := newFakeEmailSender()
	f.rt.emailSender = sender
	if err := f.db.SetDashboardURL(context.Background(), "https://cp.example.com"); err != nil {
		t.Fatal(err)
	}

	_, inv := createInvite(t, f, store.TeamRoleOwner, `{"role":"viewer","email":"mail-me@x.test"}`)
	want := "https://cp.example.com/accept-team-invite#token=" + inv.Token
	if !inv.EmailQueued || inv.Link != want {
		t.Fatalf("email_queued = %v, link has fragment = %v", inv.EmailQueued, inv.Link == want)
	}
	if got := waitForSend(t, sender.calls); got.to != "mail-me@x.test" || !strings.Contains(got.body, want) {
		t.Errorf("mail to %q lacks the invite link", got.to)
	}

	_, open := createInvite(t, f, store.TeamRoleOwner, `{"role":"viewer"}`)
	if open.EmailQueued {
		t.Error("a link invite without an email was reported as mailed")
	}
	assertNoSend(t, sender.calls)
}

func TestTeamInvites_EmailLimits(t *testing.T) {
	ctx := context.Background()
	f := newTeamFixture(t)
	sender := newFakeEmailSender()
	f.rt.emailSender = sender
	if err := f.db.SetDashboardURL(ctx, "https://cp.example.com"); err != nil {
		t.Fatal(err)
	}
	set := func(key, v string) {
		t.Helper()
		if _, err := f.rt.RuntimeSettings().Set(ctx, key, json.RawMessage(v), "test"); err != nil {
			t.Fatal(err)
		}
	}
	invite := func(email string, mailed bool) string {
		t.Helper()
		code, inv := createInvite(t, f, store.TeamRoleOwner, `{"role":"viewer","email":"`+email+`"}`)
		if code != http.StatusCreated || inv.Token == "" || inv.EmailQueued != mailed {
			t.Fatalf("invite %s = %d, email_queued %v, want created and %v", email, code, inv.EmailQueued, mailed)
		}
		if mailed {
			waitForSend(t, sender.calls)
		}
		return inv.ID
	}
	revoke := func(id string) {
		t.Helper()
		if code, out := teamDo(t, f.rt, http.MethodDelete, "/api/v1/teams/"+teamA+"/invites/"+id, "", withCookie(f.cookies[store.TeamRoleOwner])); code != http.StatusNoContent {
			t.Fatalf("revoke = %d %s", code, out)
		}
	}
	set(runtimesettings.KeyTeamsInviteMailPerRecipient, "1")
	first := invite("a@x.test", true)
	repeat := invite("a@x.test", false)
	revoke(first)
	revoke(repeat)
	over := invite("a@x.test", false)
	revoke(over)

	set(runtimesettings.KeyTeamsInviteMailPerRecipient, "3")
	revoke(invite("b@x.test", true))
	revoke(invite("b@x.test", true))
	// Lowering the live cap leaves the team at most one send.
	set(runtimesettings.KeyTeamsInviteMailPerTeam, "1")
	invite("c@x.test", true)
	invite("d@x.test", false)

	if f.rt.queueTeamInviteEmail(tokenInviteRequest(t, f), store.TeamInvite{ID: "x", TeamID: teamB, Email: "e@x.test"}, "tok") {
		t.Error("a request with an API token was mailed")
	}
	assertNoSend(t, sender.calls)
}

// tokenInviteRequest carries a valid session as well, so only the token can be the reason for a refusal.
func tokenInviteRequest(t *testing.T, f *teamFixture) *http.Request {
	t.Helper()
	r := authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodPost, "/api/v1/teams/"+teamB+"/invites", "")
	r.Header.Set("Authorization", "Bearer some-token")
	return r
}
