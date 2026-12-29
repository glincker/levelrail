package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionFeed_TeamInvitesOnlyForThatTeamsAdmins(t *testing.T) {
	f := newTeamFixture(t)
	now := time.Now()
	for id, team := range map[string]string{"inv_a": teamA, "inv_b": teamB} {
		if err := f.db.CreateTeamInvite(context.Background(), store.TeamInvite{ID: id, TeamID: team, Email: id + "@x.test", Role: store.TeamRoleViewer,
			TokenHash: id, CreatedAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(role string) []attention.Item {
		return rowsOfKind(fetchFeed(t, f.rt, authedRequest(t, f.cookies[role], http.MethodGet, "/api/v1/attention/feed", "")), attention.KindInvites)
	}
	got := rows(store.TeamRoleAdmin)
	if len(got) != 1 || got[0].Params["expired"] != "1" || got[0].Link != "/settings/teams" {
		t.Fatalf("team admin rows = %+v, want one expired invite of its own team", got)
	}
	for _, role := range []string{store.TeamRoleDeveloper, store.TeamRoleViewer} {
		if got := rows(role); len(got) != 0 {
			t.Errorf("%s rows = %+v, want none", role, got)
		}
	}
}

type failingInviteList struct{ InviteStore }

func (failingInviteList) ListPendingInvites(context.Context) ([]store.Invite, error) {
	return nil, errors.New("boom")
}

func TestAttentionFeed_TeamInvitesSurviveInstanceInviteError(t *testing.T) {
	f := newTeamFixture(t)
	now := time.Now()
	if err := f.db.CreateTeamInvite(context.Background(), store.TeamInvite{ID: "inv_a", TeamID: teamA, Email: "a@x.test", Role: store.TeamRoleViewer,
		TokenHash: "inv_a", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	f.rt.invites = failingInviteList{f.rt.invites}
	got := rowsOfKind(fetchFeed(t, f.rt, authedRequest(t, f.cookies[store.TeamRoleAdmin], http.MethodGet, "/api/v1/attention/feed", "")), attention.KindInvites)
	if len(got) != 1 || got[0].Params["pending"] != "1" {
		t.Fatalf("rows = %+v, want the team invite", got)
	}
}
