package compose

import (
	"slices"
	"strings"
	"testing"
)

func resolveWithVars(t *testing.T, body string, vars map[string]string) *File {
	t.Helper()
	f, err := Parse([]byte(body))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	f.InterpVars = vars
	resolveFile(t, f)
	return f
}

func resolveFile(t *testing.T, f *File) {
	t.Helper()
	gen := func(string, string, int) (string, error) { return "SECRET", nil }
	persist := func(string, string, string) error { return nil }
	if _, _, err := ResolveMagicVars(f, gen, persist); err != nil {
		t.Fatalf("resolve: %v", err)
	}
}

func TestInterpolatesImageLabelsCommandRestart(t *testing.T) {
	f := resolveWithVars(t, `
services:
  a:
    image: nginx:${TAG:-1.27}
    labels:
      owner: ${OWNER}
      literal: a$$b
    command: ["serve", "--port=${PORT:-80}", "$$HOME"]
    entrypoint: ["${BIN}"]
    restart: ${POLICY:-always}
`, map[string]string{"OWNER": "ops", "BIN": "/bin/run"})
	svc := f.Services["a"]
	got := []string{svc.Image, svc.Labels["owner"], svc.Labels["literal"], svc.Command[1], svc.Command[2], svc.Entrypoint[0], svc.Restart}
	want := []string{"nginx:1.27", "ops", "a$b", "--port=80", "$HOME", "/bin/run", "always"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInterpolatedImageCannotBeEmpty(t *testing.T) {
	f, err := Parse([]byte("services:\n  a:\n    image: ${NOPE:-}\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	gen := func(string, string, int) (string, error) { return "", nil }
	persist := func(string, string, string) error { return nil }
	if _, _, err := ResolveMagicVars(f, gen, persist); err == nil {
		t.Fatal("want an error for an image that substitutes to nothing")
	}
}

func TestEnvFileValuesStayLiteral(t *testing.T) {
	root := t.TempDir()
	writeComposeFile(t, root, "a.env", "HASH='$2y$10$abc'\nREQ='${NOPE:?x}'\n")
	f, err := Parse([]byte("services:\n  a:\n    image: x:1\n    env_file: ./a.env\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := f.ResolveEnvFiles(root, "."); err != nil {
		t.Fatalf("env files: %v", err)
	}
	if missing := MissingRequired(f, nil); len(missing) != 0 {
		t.Fatalf("missing = %+v, want none", missing)
	}
	resolveFile(t, f)
	env := f.Services["a"].Environment
	if env["HASH"] != "$2y$10$abc" || env["REQ"] != "${NOPE:?x}" {
		t.Fatalf("env = %q", env)
	}
}

func TestEscapedRequiredReferenceIsNotMissing(t *testing.T) {
	f, err := Parse([]byte("services:\n  a:\n    image: x:1\n    environment:\n      A: \"$${X:?gone}\"\n      B: \"${Y:?needed}\"\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	missing := MissingRequired(f, nil)
	if len(missing) != 1 || missing[0].Name != "Y" {
		t.Fatalf("missing = %+v, want only Y", missing)
	}
	if keys := RequiredEnvKeys(f)["a"]; !slices.Equal(keys, []string{"B"}) {
		t.Fatalf("required keys = %v, want [B]", keys)
	}
}

func TestUnknownHealthcheckAndResourceKeysAreReported(t *testing.T) {
	f, err := Parse([]byte(`
services:
  a:
    image: x:1
    healthcheck:
      test: ["CMD", "true"]
      intervall: 5s
      start_period: 5s
      x-note: ok
    deploy:
      resources:
        limit:
          memory: 64m
        x-note: ok
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var keys []string
	for _, u := range f.Unsupported {
		keys = append(keys, u.Key)
	}
	slices.Sort(keys)
	want := []string{"deploy.resources.limit", "healthcheck.intervall"}
	if !slices.Equal(keys, want) {
		t.Fatalf("unsupported = %v, want %v", keys, want)
	}
}

func TestHomeDirectoryVolumeIsRefused(t *testing.T) {
	for name, vol := range map[string]string{
		"short":       `"~/data:/data"`,
		"short alone": `"~:/data"`,
		"long bind":   `{type: bind, source: ~/data, target: /data}`,
		"long volume": `{type: volume, source: ~/data, target: /data}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte("services:\n  a:\n    image: x:1\n    volumes:\n      - " + vol + "\n"))
			if err == nil {
				t.Fatal("want the home directory path refused")
			}
		})
	}
}

func TestSecondYAMLDocumentIsRefused(t *testing.T) {
	const one = "services:\n  a:\n    image: x:1\n"
	cases := []struct {
		name, body string
		wantErr    bool
	}{
		{"single", one, false},
		{"leading marker", "---\n" + one, false},
		{"trailing marker", one + "---\n", false},
		{"second document", one + "---\nservices:\n  b:\n    image: y:1\n", true},
		{"second document with extends", one + "---\nx-a: {extends: b}\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.body))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestDroppedTCPPortsAreNoticed(t *testing.T) {
	cases := []struct {
		name, service string
		want          bool
	}{
		{"one port", "    ports: [\"80\"]\n", false},
		{"two ports", "    ports: [\"80\", \"9000\"]\n", true},
		{"same port twice", "    ports: [\"80\", \"8080:80\"]\n", false},
		{"extra published", "    ports: [\"80\", \"9000:9000\"]\n    x-levelrail-published-ports: [9000]\n", false},
		{"extra udp", "    ports: [\"80\", \"53:53/udp\"]\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Parse([]byte("services:\n  a:\n    image: x:1\n" + tc.service))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			got := slices.ContainsFunc(f.Notices(), func(n Notice) bool {
				return n.Level == NoticeLevelWarning && strings.HasPrefix(n.Message, "ports:")
			})
			if got != tc.want {
				t.Fatalf("notice = %v, want %v: %+v", got, tc.want, f.Notices())
			}
		})
	}
}

func TestMemReservationAcceptsComposeUnits(t *testing.T) {
	cases := []struct{ name, service, want string }{
		{"plain unit kept", "    mem_reservation: 100m\n", "100m"},
		{"mb", "    mem_reservation: 100mb\n", "104857600"},
		{"deploy reservation", "    deploy:\n      resources:\n        reservations:\n          memory: 1gb\n", "1073741824"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Parse([]byte("services:\n  a:\n    image: x:1\n" + tc.service))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			got, warns, err := ToDesiredServices("app", f)
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if got[0].Runtime == nil || got[0].Runtime.MemoryReservation != tc.want {
				t.Fatalf("runtime = %+v, want %q, warnings %v", got[0].Runtime, tc.want, warns)
			}
		})
	}
}
