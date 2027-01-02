package compose

import (
	"slices"
	"strings"
	"testing"
)

func TestEnvironmentBareName(t *testing.T) {
	const head = "services:\n  a:\n    image: x:1\n    environment:"
	forms := map[string]string{
		"list": " [\"SET\", \"EMPTY=\", \"SERVICE_FQDN_A\"]\n",
		"map":  "\n      SET:\n      EMPTY: \"\"\n      SERVICE_FQDN_A:\n",
	}
	for form, env := range forms {
		for _, set := range []bool{false, true} {
			f, err := Parse([]byte(head + env))
			if err != nil {
				t.Fatalf("%s: parse: %v", form, err)
			}
			if set {
				f.InterpVars = map[string]string{"SET": "yes"}
			}
			noticed := slices.ContainsFunc(f.Notices(), func(n Notice) bool { return strings.Contains(n.Message, "SET has no value") })
			if noticed == set {
				t.Errorf("%s set=%v: notice = %v", form, set, noticed)
			}
			if _, _, err := ResolveMagicVars(f, func(string, string, int) (string, error) { return "g", nil }, func(string, string, string) error { return nil }); err != nil {
				t.Fatalf("%s: resolve: %v", form, err)
			}
			got := f.Services["a"].Environment
			value, present := got["SET"]
			if present != set || (set && value != "yes") {
				t.Errorf("%s set=%v: SET = %q present=%v", form, set, value, present)
			}
			for _, key := range []string{"EMPTY", "SERVICE_FQDN_A"} {
				if _, ok := got[key]; !ok {
					t.Errorf("%s: %s was dropped", form, key)
				}
			}
		}
	}
}

func TestLabelsListForm(t *testing.T) {
	f, err := Parse([]byte("services:\n  a:\n    image: x:1\n    labels: [\"team=platform\", \"flag\"]\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := f.Services["a"].Labels
	if v, ok := got["flag"]; got["team"] != "platform" || !ok || v != "" {
		t.Fatalf("labels = %v", got)
	}
}

func TestPortsInterpolation(t *testing.T) {
	cases := []struct {
		name, ports string
		vars        map[string]string
		port        int
		wantErr     bool
	}{
		{"default", `["${PORT:-8080}:80"]`, nil, 80, false},
		{"variable", `["${PORT}"]`, map[string]string{"PORT": "3000"}, 3000, false},
		{"variable over default", `["${PORT:-80}"]`, map[string]string{"PORT": "90"}, 90, false},
		{"long form", `[{target: "${PORT:-81}"}]`, nil, 81, false},
		{"unset", `["${PORT}"]`, nil, 0, true},
		{"not a port", `["${PORT}"]`, map[string]string{"PORT": "hunter2"}, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Parse([]byte("services:\n  a:\n    image: x:1\n    ports: " + tc.ports + "\n"))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			f.InterpVars = tc.vars
			err = f.ResolvePorts()
			if (err != nil) != tc.wantErr {
				t.Fatalf("resolve error = %v, want error %v", err, tc.wantErr)
			}
			if err != nil {
				if strings.Contains(err.Error(), "hunter2") {
					t.Fatalf("error quotes the value: %v", err)
				}
				return
			}
			got, _, err := ToDesiredServices("app", f)
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if got[0].Port != tc.port {
				t.Fatalf("port = %d, want %d", got[0].Port, tc.port)
			}
		})
	}
}

func TestMultiDocumentRefused(t *testing.T) {
	_, err := Parse([]byte("services:\n  a:\n    image: x:1\n---\nservices:\n  b:\n    image: y:1\n"))
	if err == nil || !strings.Contains(err.Error(), "more than one YAML document") {
		t.Fatalf("err = %v", err)
	}
}
