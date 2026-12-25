package search_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/store/storetest"
)

func dbDoc(name, body string) search.Doc {
	return search.Doc{Ref: "database:" + name, Kind: search.KindDatabase, Title: name, Body: body,
		Prefix: "database:", Name: name, Ability: "read", Href: "/databases/" + name}
}

func intentService(t *testing.T, apps, dbs []string) *search.Service {
	t.Helper()
	names := func(in []string) func(context.Context) ([]string, error) {
		return func(context.Context) ([]string, error) { return in, nil }
	}
	var appDocs, dbDocs []search.Doc
	for _, n := range apps {
		appDocs = append(appDocs, appDoc(n, "nginx"))
	}
	for _, n := range dbs {
		dbDocs = append(dbDocs, dbDoc(n, "postgres 16"))
	}
	deploy := func(id, body string, age time.Duration) search.Doc {
		return search.Doc{Ref: "deployment:" + id, Kind: search.KindDeployment, Title: "Deploy blog " + id, Body: body, App: "blog",
			Prefix: "app:", Name: "blog", Ability: "read", UpdatedAt: time.Now().Add(-age)}
	}
	return search.New(storetest.Open(t), nil,
		staticProvider{search.KindApp, appDocs},
		staticProvider{search.KindDatabase, dbDocs},
		staticProvider{search.KindDeployment, []search.Doc{deploy("d1", "failed main", 0), deploy("d2", "live main", 0), deploy("d3", "failed main", 90*24*time.Hour)}},
		search.ActionsProvider{AppNames: names(apps), DatabaseNames: names(dbs)},
	)
}

func allowAll(string, string, string) bool { return true }

func TestIntentLeads(t *testing.T) {
	svc := intentService(t, []string{"blog", "api", "api-gateway"}, []string{"orders"})
	c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(allowAll)}
	for _, tc := range []struct{ q, locale, ref, href string }{
		{"restart my blog", "en", "action:app.restart:blog", "/apps/blog?action=restart"},
		{"restrat blog", "en", "action:app.restart:blog", "/apps/blog?action=restart"},
		{"why is blgo down", "en", "action:app.diagnose:blog", "/apps/blog/overview"},
		{"start api", "en", "action:app.start:api", "/apps/api?action=start"},
		{"stop orders", "en", "action:db.stop:orders", "/databases/orders?action=stop"},
		{"why is blog down", "en", "action:app.diagnose:blog", "/apps/blog/overview"},
		{"why did my blog deploy fail", "en", "action:app.diagnose:blog", "/apps/blog/overview"},
		{"add shop.example.com to blog", "en", "action:app.add-domain:blog", "/apps/blog/domains?domain=shop.example.com"},
		{"failed deploys", "en", "page:deployments", "/deployments?status=failed"},
		{"failed deploys blog", "en", "page:deployments", "/deployments?app=blog&status=failed"},
		{"logs orders", "en", "page:database-logs:orders", "/databases/orders/logs"},
		{"blogを再起動してください", "ja", "action:app.restart:blog", "/apps/blog?action=restart"},
	} {
		got, err := svc.Search(context.Background(), c, search.Request{Q: tc.q, Locale: tc.locale})
		if err != nil {
			t.Fatal(err)
		}
		if got.Interpretation == nil || got.Interpretation.IntentRef != tc.ref || len(got.Hits) == 0 || got.Hits[0].Ref != tc.ref || got.Hits[0].Href != tc.href {
			t.Errorf("%q leads with %+v (interpretation %+v), want %s %s", tc.q, got.Hits, got.Interpretation, tc.ref, tc.href)
		}
	}
}

// A typo, a body word or the middle of a name may list a state change but never lead with it.
func TestWeakMatchNeverLeadsWithAStateChange(t *testing.T) {
	svc := intentService(t, []string{"blog", "api"}, []string{"orders"})
	c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(allowAll)}
	for q, ref := range map[string]string{
		"restart blgo": "action:app.restart:blog", "stop postgres": "action:db.stop:orders", "backup rder": "action:db.backup-now:orders",
	} {
		got, err := svc.Search(context.Background(), c, search.Request{Q: q})
		if err != nil {
			t.Fatal(err)
		}
		if got.Interpretation == nil || got.Interpretation.IntentRef != "" || !slices.Contains(refs(got), ref) {
			t.Errorf("%q = %v (interpretation %+v), want %s as an ordinary hit", q, refs(got), got.Interpretation, ref)
		}
	}
}

func TestAddDomainPageNeedsAWritableApp(t *testing.T) {
	svc := intentService(t, []string{"blog", "api"}, nil)
	for want, writable := range map[string]string{"page:add-domain": "api", "": "none"} {
		c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(func(_, name, ability string) bool { return ability == "read" || name == writable })}
		got, err := svc.Search(context.Background(), c, search.Request{Q: "add domain"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Interpretation == nil || got.Interpretation.IntentRef != want {
			t.Errorf("writable %s: interpretation %+v, want intent %q", writable, got.Interpretation, want)
		}
	}
}

func TestIntentNeedsOneClearTarget(t *testing.T) {
	svc := intentService(t, []string{"api-one", "api-two"}, nil)
	c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(allowAll)}
	for _, q := range []string{"restart api", "why is my site down", "failed deploys nosuchapp", "api"} {
		got, err := svc.Search(context.Background(), c, search.Request{Q: q})
		if err != nil {
			t.Fatal(err)
		}
		if got.Interpretation != nil && got.Interpretation.IntentRef != "" {
			t.Errorf("%q resolved to %s", q, got.Interpretation.IntentRef)
		}
	}
}

func TestVerbsNeverOfferOtherVerbs(t *testing.T) {
	svc := intentService(t, []string{"blog", "api"}, []string{"orders"})
	c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(allowAll)}
	for q, want := range map[string]string{"start": "start", "start api": "start", "stop api": "stop", "restart": "restart", "delete api": "none", "create api": "none", "add api": "add-domain"} {
		got, err := svc.Search(context.Background(), c, search.Request{Q: q, Kind: search.KindAction})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Hits) == 0 && want != "none" {
			t.Errorf("%q found nothing", q)
		}
		for _, h := range got.Hits {
			if _, verb, _ := strings.Cut(h.Action.ID, "."); !strings.HasPrefix(h.Action.ID, "global.") && verb != want {
				t.Errorf("%q offered %s", q, h.Ref)
			}
		}
	}
}

func TestIntentResolvesOnlyAuthorizedNames(t *testing.T) {
	svc := intentService(t, []string{"blog", "blog-secret"}, nil)
	hide := search.Caller{PrincipalID: "user:1", Authz: allowFunc(func(_, name, _ string) bool { return name != "blog-secret" })}
	for _, q := range []string{"restart blog-secret", "why is blog-secret down", "failed deploys blog-secret"} {
		got, err := svc.Search(context.Background(), hide, search.Request{Q: q})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range got.Hits {
			if strings.Contains(h.Ref+h.Title+h.Href, "secret") {
				t.Errorf("%q leaked %s", q, h.Ref)
			}
		}
	}
	readOnly := search.Caller{PrincipalID: "user:1", Authz: allowFunc(func(_, _, ability string) bool { return ability == "read" })}
	got, err := svc.Search(context.Background(), readOnly, search.Request{Q: "restart blog", Kind: search.KindAction})
	if err != nil || len(got.Hits) != 0 {
		t.Errorf("a reader was offered %v (%v)", refs(got), err)
	}
}

func TestDeploymentStateAndTimeFilterHits(t *testing.T) {
	svc := intentService(t, []string{"blog"}, nil)
	c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(allowAll)}
	got, err := svc.Search(context.Background(), c, search.Request{Q: "failed deploys last week"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"page:deployments", "deployment:d1"}; !slices.Equal(refs(got), want) {
		t.Errorf("hits = %v, want %v", refs(got), want)
	}
}

func TestInterpretationParts(t *testing.T) {
	svc := intentService(t, []string{"blog"}, nil)
	c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(allowAll)}
	got, err := svc.Search(context.Background(), c, search.Request{Q: "failed deploys yesterday env:prod blog", TZ: "Asia/Tokyo"})
	if err != nil || got.Interpretation == nil {
		t.Fatalf("no interpretation: %v", err)
	}
	want := []search.InterpretationPart{
		{Type: "text", Value: "blog", Without: "deployment failed yesterday env:prod"},
		{Type: "kind", Value: "deployment", Without: "blog failed yesterday env:prod"},
		{Type: "state", Value: "failed", Without: "blog deployment yesterday env:prod"},
		{Type: "time", Value: "yesterday", Without: "blog deployment failed env:prod"},
		{Type: "env", Value: "prod", Without: "blog deployment failed yesterday"},
	}
	if !slices.Equal(got.Interpretation.Parts, want) {
		t.Errorf("parts = %+v, want %+v", got.Interpretation.Parts, want)
	}
	if h := got.Interpretation.Since.Hour(); h != 0 {
		t.Errorf("since starts at hour %d, want local midnight", h)
	}
	if plain, _ := svc.Search(context.Background(), c, search.Request{Q: "blog"}); plain.Interpretation != nil {
		t.Errorf("a plain name was interpreted: %+v", plain.Interpretation)
	}
}

func TestPageContext(t *testing.T) {
	svc := intentService(t, []string{"blog", "api", "secret"}, []string{"orders"})
	hideSecret := allowFunc(func(_, name, _ string) bool { return name != "secret" })
	c := search.Caller{PrincipalID: "user:1", Authz: hideSecret}
	run := func(q, hint string) search.Response {
		got, err := svc.Search(context.Background(), c, search.Request{Q: q, Context: hint})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, tc := range []struct{ q, hint, ref string }{
		{"restart", "app:blog", "action:app.restart:blog"},
		{"add domain", "app:blog", "action:app.add-domain:blog"},
		{"logs", "database:orders", "page:database-logs:orders"},
		{"restart api", "app:blog", "action:app.restart:api"},
		{"add node", "app:blog", "action:global.add-node"},
		{"restart database", "app:blog", ""},
		{"restart app", "app:blog", "action:app.restart:blog"},
		{"stop failing apps", "app:blog", ""},
		{"restart failed", "app:blog", ""},
		{"start stopped apps", "app:blog", ""},
		{"restart apps", "app:blog", ""},
		{"stop stopped databases", "database:orders", ""},
		{"stop databases", "database:orders", ""},
	} {
		got := run(tc.q, tc.hint)
		if got.Interpretation == nil || got.Interpretation.IntentRef != tc.ref {
			t.Errorf("%q on %s = %+v, want %s", tc.q, tc.hint, got.Interpretation, tc.ref)
			continue
		}
		if used := got.Interpretation.Context == tc.hint; used != strings.HasSuffix(tc.ref, tc.hint[strings.Index(tc.hint, ":"):]) {
			t.Errorf("%q on %s context = %q", tc.q, tc.hint, got.Interpretation.Context)
		}
	}
	// A hidden resource answers exactly like a missing one, and like no hint at all.
	want := run("restart", "")
	for _, hint := range []string{"app:secret", "app:ghost", "node:blog"} {
		if got := run("restart", hint); !reflect.DeepEqual(got, want) {
			t.Errorf("hint %s changed the answer: %+v, want %+v", hint, got, want)
		}
	}
}

func TestWhyIsMySiteDownLeadsWithEachFailingApp(t *testing.T) {
	deploy := func(app, status string, age time.Duration) search.Doc {
		return search.Doc{Ref: "deployment:" + app + status, Kind: search.KindDeployment, Title: "Deploy " + app, Body: status + " main",
			App: app, Prefix: "app:", Name: app, Ability: "read", UpdatedAt: time.Now().Add(-age)}
	}
	names := func(context.Context) ([]string, error) { return []string{"api", "blog", "shop"}, nil }
	none := func(context.Context) ([]string, error) { return nil, nil }
	c := search.Caller{PrincipalID: "user:1", Authz: allowFunc(allowAll)}
	ask := func(deploys ...search.Doc) search.Response {
		svc := search.New(storetest.Open(t), nil,
			staticProvider{search.KindApp, []search.Doc{appDoc("api", "nginx"), appDoc("blog", "nginx"), appDoc("shop", "nginx")}},
			staticProvider{search.KindDeployment, deploys},
			staticProvider{search.KindTemplate, []search.Doc{{Ref: "template:kuma", Kind: search.KindTemplate, Title: "Uptime Kuma",
				Body: "why is my site down", Prefix: "global:", Name: "kuma", Ability: "read"}}},
			search.ActionsProvider{AppNames: names, DatabaseNames: none},
		)
		got, err := svc.Search(context.Background(), c, search.Request{Q: "why is my site down"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := ask(deploy("blog", "failed", time.Minute), deploy("shop", "failed", time.Hour), deploy("api", "live", time.Minute), deploy("api", "failed", time.Hour))
	if want := []string{"action:app.diagnose:blog", "action:app.diagnose:shop"}; !slices.Equal(refs(got), want) || got.Interpretation.IntentRef != want[0] {
		t.Errorf("hits = %v (%+v), want %v", refs(got), got.Interpretation, want)
	}
	if len(got.Hits) > 0 && got.Hits[0].Subtitle != "" {
		t.Errorf("action subtitle shows keywords: %q", got.Hits[0].Subtitle)
	}
	calm := ask(deploy("blog", "live", time.Hour), deploy("blog", "canceled", 0), deploy("shop", "live", 0), deploy("api", "live", 0))
	if !slices.Equal(refs(calm), []string{"page:nothing-failing"}) {
		t.Errorf("nothing failing = %v", refs(calm))
	}
	partial := ask(deploy("blog", "live", 0), deploy("shop", "building", 0))
	if want := []string{"action:app.diagnose:api", "action:app.diagnose:shop"}; !slices.Equal(refs(partial), want) {
		t.Errorf("partial window = %v, want %v", refs(partial), want)
	}
	stale := ask(deploy("blog", "canceled", 0), deploy("blog", "failed", time.Hour))
	if want := []string{"action:app.diagnose:blog"}; !slices.Equal(refs(stale), want) {
		t.Errorf("canceled over failed = %v, want %v", refs(stale), want)
	}
}
