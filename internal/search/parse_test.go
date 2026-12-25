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

func TestParseLexiconWords(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 30, 0, 0, time.UTC)
	cases := []struct {
		q, locale string
		verb      search.Verb
		state     search.State
		kind      search.Kind
		object    string
	}{
		{"blog neu", "de", "", "", "", "blog"},
		{"neue blog", "de", "", "", "", "neue"},
		{"starte neu blog", "de", "restart", "", "", "blog"},
		{"blog zurücksetzen", "de", "", "", "", "blog"},
		{"deploye blog", "de", "deploy", "", "", "blog"},
		{"sichere blog", "de", "backup", "", "", "blog"},
		{"blog anzeigen", "de", "show", "", "", "blog"},
		{"blog erneut deployen", "de", "deploy", "", "", "blog"},
		{"zeige projekt", "de", "show", "", "project", ""},
		{"zeige zertifikat", "de", "show", "", "certificate", ""},
		{"nuevo blog", "es", "", "", "", "nuevo"},
		{"nueva blog", "es", "", "", "", "nueva"},
		{"reinicia de nuevo blog", "es", "restart", "", "", "blog"},
		{"apaga blog", "es", "stop", "", "", "blog"},
		{"apagar blog", "es", "stop", "", "", "blog"},
		{"deten blog", "es", "stop", "", "", "blog"},
		{"redespliega blog", "es", "deploy", "", "", "blog"},
		{"borra base de datos", "es", "remove", "", "database", ""},
		{"blog parada", "es", "", "stopped", "", "blog"},
		{"muestra proyecto", "es", "show", "", "project", ""},
		{"muestra certificado", "es", "show", "", "certificate", ""},
		{"nouveau blog", "fr", "", "", "", "nouveau"},
		{"nouvelle blog", "fr", "", "", "", "nouvelle"},
		{"relance à nouveau blog", "fr", "restart", "", "", "blog"},
		{"restaure blog", "fr", "", "", "", "restaure"},
		{"restaurer blog", "fr", "", "", "", "restaurer"},
		{"revenir en arrière blog", "fr", "rollback", "", "", "blog"},
		{"blog arrete", "fr", "stop", "", "", "blog"},
		{"stoppe blog", "fr", "stop", "", "", "blog"},
		{"redéployer blog", "fr", "deploy", "", "", "blog"},
		{"supprime base de données", "fr", "remove", "", "database", ""},
		{"blog ne marche pas", "fr", "", "failing", "", "blog"},
		{"affiche projet", "fr", "show", "", "project", ""},
		{"novo blog", "pt-BR", "", "", "", "novo"},
		{"nova blog", "pt-BR", "", "", "", "nova"},
		{"reinicie de novo blog", "pt-BR", "restart", "", "", "blog"},
		{"cópia blog", "pt-BR", "", "", "", "cópia"},
		{"cópia de segurança blog", "pt-BR", "backup", "", "", "blog"},
		{"apague banco de dados", "pt-BR", "remove", "", "database", ""},
		{"desligue blog", "pt-BR", "stop", "", "", "blog"},
		{"desligar blog", "pt-BR", "stop", "", "", "blog"},
		{"mostre projeto", "pt-BR", "show", "", "project", ""},
		{"mostre certificado", "pt-BR", "show", "", "certificate", ""},
		{"новый blog", "ru", "", "", "", "новый"},
		{"новое blog", "ru", "", "", "", "новое"},
		{"перезагрузить blog", "ru", "restart", "", "", "blog"},
		{"выключи blog", "ru", "stop", "", "", "blog"},
		{"удали базу данных", "ru", "remove", "", "database", ""},
		{"база данных упала", "ru", "", "failing", "database", ""},
		{"покажи мне blog", "ru", "show", "", "", "blog"},
		{"покажи проект", "ru", "show", "", "project", ""},
		{"покажи сертификат", "ru", "show", "", "certificate", ""},
		{"重新部署blog", "zh-CN", "deploy", "", "", "blog"},
		{"停掉blog", "zh-CN", "stop", "", "", "blog"},
		{"关掉blog", "zh-CN", "stop", "", "", "blog"},
		{"删掉blog", "zh-CN", "remove", "", "", "blog"},
		{"回退blog", "zh-CN", "rollback", "", "", "blog"},
		{"blog不正常", "zh-CN", "", "failing", "", "blog"},
		{"blog无法启动", "zh-CN", "", "failing", "", "blog"},
		{"blog启动失败", "zh-CN", "", "failed", "", "blog"},
		{"查看项目", "zh-CN", "show", "", "project", ""},
		{"查看证书", "zh-CN", "show", "", "certificate", ""},
		{"blogを再デプロイ", "ja", "deploy", "", "", "blog"},
		{"blogを新規作成", "ja", "create", "", "", "blog"},
		{"blogを止めてください", "ja", "stop", "", "", "blog"},
		{"blogが起動しない", "ja", "", "failing", "", "blog"},
		{"blogが起動できない", "ja", "", "failing", "", "blog"},
		{"blogがエラー", "ja", "", "failed", "", "blog"},
		{"プロジェクトを表示", "ja", "show", "", "project", ""},
		{"証明書を表示", "ja", "show", "", "certificate", ""},
	}
	for _, c := range cases {
		got := search.Parse(c.q, now, time.UTC, c.locale)
		if got.Verb != c.verb || got.State != c.state || got.ObjectKind != c.kind || got.Object != c.object {
			t.Errorf("Parse(%q, %s) = %+v", c.q, c.locale, got)
		}
	}
}
