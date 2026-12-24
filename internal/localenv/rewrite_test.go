package localenv

import (
	"reflect"
	"testing"
)

func TestRewrite(t *testing.T) {
	targets := []Target{{Host: "db-main", Port: 5001}, {Host: "db-cache", Port: 5002}}
	cases := []struct{ name, in, want string }{
		{"url with port", "postgres://main:p%40ss@db-main:5432/main?sslmode=require", "postgres://main:p%40ss@127.0.0.1:5001/main?sslmode=require"},
		{"url default port", "redis://db-cache/0", "redis://127.0.0.1:5002/0"},
		{"host text in user and path stays", "postgres://db-main:db-main@db-main/db-main", "postgres://db-main:db-main@127.0.0.1:5001/db-main"},
		{"jdbc", "jdbc:postgresql://db-main:5432/main", "jdbc:postgresql://127.0.0.1:5001/main"},
		{"seed list keeps strangers", "mongodb://u:p@db-main:27017,other:27017/x", "mongodb://u:p@127.0.0.1:5001,other:27017/x"},
		{"two urls", "redis://db-cache:6379,redis://db-main:6379", "redis://127.0.0.1:5002,redis://127.0.0.1:5001"},
		{"host and port pair", "DB-MAIN:5432", "127.0.0.1:5001"},
		{"go mysql dsn", "u:p@tcp(db-main:3306)/main", "u:p@tcp(127.0.0.1:5001)/main"},
		{"libpq keywords", "host=db-main port=5432 user=main", "host=127.0.0.1 port=5001 user=main"},
		{"libpq without port", "host=db-main user=main", "host=127.0.0.1 user=main port=5001"},
		{"longer host is another host", "postgres://u:p@db-main2:5432/x", "postgres://u:p@db-main2:5432/x"},
		{"host in prose", "talks to db-main, often", "talks to db-main, often"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := map[string]string{"V": c.in}
			Rewrite(env, targets)
			if env["V"] != c.want {
				t.Fatalf("got %q, want %q", env["V"], c.want)
			}
		})
	}
}

func TestRewriteHostVariables(t *testing.T) {
	env := map[string]string{"DB_HOST": "db-main", "DB_PORT": "5432", "PORT": "3000", "CACHE_HOST": "db-cache"}
	res := Rewrite(env, []Target{{Host: "db-main", Port: 5001}, {Host: "db-cache", Port: 5002}})
	want := map[string]string{"DB_HOST": "127.0.0.1", "DB_PORT": "5001", "PORT": "3000", "CACHE_HOST": "127.0.0.1"}
	if !reflect.DeepEqual(env, want) {
		t.Fatalf("env = %v", env)
	}
	if !reflect.DeepEqual(res.Changed, []string{"CACHE_HOST", "DB_HOST", "DB_PORT"}) || res.NoPort["CACHE_HOST"] != 5002 || len(res.NoPort) != 1 {
		t.Fatalf("result = %+v", res)
	}
}

func TestURLStaysOnLoopback(t *testing.T) {
	cases := map[string]Login{
		"postgres://main:a%2Fb@127.0.0.1:5001/main?sslmode=require": {Engine: "postgres", User: "main", Password: "a/b", Database: "main", Port: 5001, TLS: true},
		"rediss://:pw@127.0.0.1:5001":                               {Engine: "redis", Password: "pw", Port: 5001, TLS: true},
		"mongodb://m:pw@127.0.0.1:5001/m?authSource=admin":          {Engine: "mongodb", User: "m", Password: "pw", Database: "m", Port: 5001},
		"http://127.0.0.1:5001":                                     {Engine: "qdrant", Port: 5001},
	}
	for want, in := range cases {
		if got, ok := URL(in); !ok || got != want {
			t.Errorf("URL(%s) = %q, want %q", in.Engine, got, want)
		}
	}
	if _, ok := URL(Login{Engine: "unknown"}); ok {
		t.Error("an unknown engine must not get a guessed URL")
	}
}
