package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSQLSchedulesCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		const row = `{"id":"ss_1","name":"old sessions","sql":"delete from sessions","writes":true,"cron":"0 3 * * *","timezone":"UTC","enabled":true}`
		switch r.Method {
		case http.MethodPost:
			_, _ = w.Write([]byte(row))
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte("[" + row + "]"))
		}
	}))
	defer srv.Close()
	base := "/api/v1/databases/main/sql-schedules"
	add := []string{"add", "main", "--name", "old sessions", "--cron", "0 3 * * *", "--sql", "delete from sessions", "--write"}
	cases := []struct {
		name string
		args []string
		ok   bool
		call string
		out  string
	}{
		{"write without the name is refused locally", add, false, "", "--confirm main"},
		{"confirmed write", append(append([]string{}, add...), "--confirm", "main"), true, "POST " + base + "/write", "scheduled old sessions"},
		{"delete shows the statement first", []string{"delete", "main", "ss_1"}, true, "GET " + base, "delete from sessions"},
		{"delete", []string{"delete", "main", "ss_1", "--yes"}, true, "DELETE " + base + "/ss_1", "deleted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls = nil
			var out, errOut bytes.Buffer
			code := run("levelrail-cli", append(append([]string{"databases", "sql-schedules"}, tc.args...), "--api-url", srv.URL), &out, &errOut, func(string) (string, bool) { return "", false })
			if (code == exitOK) != tc.ok || strings.Join(calls, ",") != tc.call || !strings.Contains(out.String()+errOut.String(), tc.out) {
				t.Fatalf("code = %d, calls = %v, output = %s%s", code, calls, out.String(), errOut.String())
			}
		})
	}
}
