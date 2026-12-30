package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// TestAppRemovalPlan_TeamCaller: another team's app is a count, and instance resources stay closed.
func TestAppRemovalPlan_TeamCaller(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	set := func(app string, domains []string, env map[string]string) {
		t.Helper()
		svc, err := f.db.GetDesiredService(ctx, app)
		if err != nil {
			t.Fatal(err)
		}
		svc.Domains, svc.Env = domains, env
		if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
			t.Fatal(err)
		}
	}
	set(appA, []string{"a.example.com"}, nil)
	set(appA2, nil, map[string]string{"API_URL": "https://a.example.com/v1?key=hidden-value", "OTHER": "https://aa.example.com"})
	set(appB, nil, map[string]string{"API_URL": "https://a.example.com"})

	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/apps/"+appA+"/removal-plan", "", withCookie(f.cookies["admin"]))
	var plan appRemovalPlan
	if err := json.Unmarshal([]byte(body), &plan); err != nil || code != http.StatusOK {
		t.Fatalf("plan = %d %s (%v)", code, body, err)
	}
	want := removalReference{App: appA2, Kind: removalRefVariable, Detail: "API_URL"}
	if len(plan.UsedBy) != 1 || plan.UsedBy[0] != want || plan.UsedByHidden != 1 {
		t.Errorf("used by = %+v hidden %d, want %+v and 1 hidden", plan.UsedBy, plan.UsedByHidden, want)
	}
	if strings.Contains(body, appB) || strings.Contains(body, "hidden-value") {
		t.Errorf("plan leaks another team's app or a value: %s", body)
	}
	for _, g := range plan.Groups {
		if (g.Kind == removalStatus || g.Kind == removalMonitors) && (g.Allowed || g.Reason != removalReasonNoAccess) {
			t.Errorf("group %s = %+v, want no access", g.Kind, g)
		}
	}
	if code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/apps/"+appB+"/removal-plan", "", withCookie(f.cookies["admin"])); code == http.StatusOK {
		t.Errorf("plan of another team's app = %d %s, want refused", code, body)
	}
}

// TestAppRemovalPlan_MasksRepoURL: a reader of the plan must not see the git password.
func TestAppRemovalPlan_MasksRepoURL(t *testing.T) {
	f := newTeamFixture(t)
	repo := (&url.URL{Scheme: "https", User: url.UserPassword("bot", "hidden-value"), Host: "git.example.com", Path: "/g/p.git"}).String()
	if err := f.db.SaveGitSource(context.Background(), store.GitSource{ServiceName: appA, RepoURL: repo, Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/apps/"+appA+"/removal-plan", "", withCookie(f.cookies["admin"]))
	if code != http.StatusOK || !strings.Contains(body, "git.example.com") || strings.Contains(body, "hidden-value") {
		t.Errorf("plan = %d %s, want the repo without its password", code, body)
	}
}

func TestRemovalAddressMatching(t *testing.T) {
	hosts := map[string]bool{"a.example.com": true}
	for value, want := range map[string]bool{
		"https://a.example.com/x":        true,
		"postgres://u:p@A.example.com:5": true,
		"https://aa.example.com":         false,
		"https://a.example.com.evil.io":  false,
		"":                               false,
	} {
		if got := removalMentionsHost(value, hosts); got != want {
			t.Errorf("removalMentionsHost(%q) = %v, want %v", value, got, want)
		}
	}
	for value, want := range map[string]bool{"web": false, "web:3000": true, "http://web/x": true, "http://web2": false} {
		if got := removalAddresses(value, "web"); got != want {
			t.Errorf("removalAddresses(%q) = %v, want %v", value, got, want)
		}
	}
}
