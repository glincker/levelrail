package search_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/search"
)

func TestParse(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 30, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	blog := []string{"blog"}
	domain := map[string]string{"domain": "blog.example.com"}
	cases := []struct {
		q, locale string
		want      search.Parsed
	}{
		{"why is my site down", "en", search.Parsed{Verb: search.VerbDiagnose, ObjectKind: search.KindApp, State: search.StateFailing}},
		{"why did my deploy fail", "en", search.Parsed{Verb: search.VerbDiagnose, ObjectKind: search.KindDeployment, State: search.StateFailed}},
		{"restart my blog", "en", search.Parsed{Verb: search.VerbRestart, Object: "blog", Terms: blog}},
		{"restrat blog", "en", search.Parsed{Verb: search.VerbRestart, Object: "blog", Terms: blog}},
		{"start api", "en", search.Parsed{Verb: search.VerbStart, Object: "api", Terms: []string{"api"}}},
		{"add blog.example.com to blog", "en", search.Parsed{Verb: search.VerbAdd, ObjectKind: search.KindApp, Object: "blog", Terms: blog, Args: domain}},
		{"failed deploys yesterday", "en", search.Parsed{ObjectKind: search.KindDeployment, State: search.StateFailed, Since: day(9), Until: day(10)}},
		{"deploy blog", "en", search.Parsed{Verb: search.VerbDeploy, Object: "blog", Terms: blog}},
		{"restart postgres", "en", search.Parsed{Verb: search.VerbRestart, Object: "postgres", Terms: []string{"postgres"}}},
		{"restart remote", "en", search.Parsed{Verb: search.VerbRestart, Object: "remote", Terms: []string{"remote"}}},
		{"show logs app:web today", "en", search.Parsed{Verb: search.VerbLogs, Object: "web", Scopes: search.Scopes{App: "web"}, Since: day(10)}},
		{`delete db "old data"`, "en", search.Parsed{Verb: search.VerbRemove, ObjectKind: search.KindDatabase, Object: "old data", Terms: []string{"old data"}}},
		{"warum ist blog kaputt", "de-DE", search.Parsed{Verb: search.VerbDiagnose, State: search.StateFailing, Object: "blog", Terms: blog}},
		{"blogを再起動してください", "ja", search.Parsed{Verb: search.VerbRestart, Object: "blog", Terms: blog}},
		{"ブログを再起動", "ja", search.Parsed{Verb: search.VerbRestart, Object: "ブログ", Terms: []string{"ブログ"}}},
		{"为什么网站打不开", "zh-CN", search.Parsed{Verb: search.VerbDiagnose, ObjectKind: search.KindApp, State: search.StateFailing}},
		{"重新启动blog", "zh", search.Parsed{Verb: search.VerbRestart, Object: "blog", Terms: blog}},
	}
	for _, c := range cases {
		if got := search.Parse(c.q, now, time.UTC, c.locale); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q, %s) = %+v, want %+v", c.q, c.locale, got, c.want)
		}
	}
}

func TestParseQueryDropsFillerWords(t *testing.T) {
	if got := search.ParseQuery("restart my blog").Text; !reflect.DeepEqual(got, []string{"restart", "blog"}) {
		t.Errorf("filler kept: %v", got)
	}
	if got := search.ParseQuery("the of").Text; !reflect.DeepEqual(got, []string{"the", "of"}) {
		t.Errorf("all filler query = %v", got)
	}
}
