package compose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoCheckout(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, body := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func resolveIn(root, body string, vars map[string]string) (RepoCompose, error) {
	return ResolveRepo([]byte(body), RepoSource{
		Root: root, ComposePath: "docker/compose.yml", Vars: vars,
		ImageFor: func(s string) string { return "shop-" + s + ":abc" },
	})
}

func TestResolveRepoInlinesFilesAndBuilds(t *testing.T) {
	const nginx = "server {\n\tproxy_set_header Host $host;\n}\n"
	root := repoCheckout(t, map[string]string{
		"docker/nginx.conf": nginx, "docker/run.sh": "#!/bin/sh\necho $1\n", "shared/app.toml": "a = 1\n",
		"docker/app.env": "TOKEN=pa$$word\nMODE=file\n", "api/Dockerfile": "FROM scratch\n",
	})
	if err := os.Chmod(filepath.Join(root, "docker/run.sh"), 0o700); err != nil { //nolint:gosec // the executable bit is what is tested
		t.Fatal(err)
	}
	got, err := resolveIn(root, `
x-common: &common
  environment: {MODE: inline, RATIO: 1.10}
  env_file: [app.env, missing.env]
services:
  web:
    <<: *common
    image: nginx:1.27
    volumes:
      - ./nginx.conf:/etc/nginx/nginx.conf:ro
      - {type: bind, source: ../shared/app.toml, target: /etc/app.toml}
      - data:/data
    configs: [{source: extra, target: /etc/extra}]
  api:
    <<: *common
    pull_policy: build
    volumes: ["./run.sh:/run.sh"]
    build:
      context: ../api
      target: ${STAGE:-prod}
      args: {VERSION: "${VERSION}", PLAIN: x}
      cache_from: [a]
configs:
  extra: {file: nginx.conf}
`, map[string]string{"VERSION": "2"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(got.Body)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveMagicVars(f, nil, nil); err != nil {
		t.Fatal(err)
	}
	svcs, _, err := ToDesiredServices("shop", f)
	if err != nil {
		t.Fatalf("rewritten file is not deployable: %v\n%s", err, got.Body)
	}
	api, web := svcs[0], svcs[1]
	files := map[string]string{}
	for _, sf := range web.Files {
		files[sf.Path] = sf.Content
	}
	if files["/etc/nginx/nginx.conf"] != nginx || files["/etc/extra"] != nginx || files["/etc/app.toml"] != "a = 1\n" {
		t.Errorf("web files = %q", files)
	}
	if len(web.BindMounts) != 0 || len(web.Volumes) != 1 {
		t.Errorf("web mounts = %+v %+v", web.BindMounts, web.Volumes)
	}
	if web.Env["TOKEN"] != "pa$$word" || web.Env["MODE"] != "inline" || web.Env["RATIO"] != "1.10" {
		t.Errorf("web env = %q", web.Env)
	}
	if api.Image != "shop-api:abc" || api.PullPolicy != "" || len(api.Files) != 1 || api.Files[0].Mode != "0755" {
		t.Errorf("api = %+v", api)
	}
	if len(got.Builds) != 1 {
		t.Fatalf("builds = %+v", got.Builds)
	}
	b := got.Builds[0]
	if b.Service != "api" || b.ContextDir != "api" || b.Target != "prod" || b.Args["VERSION"] != "2" || b.Args["PLAIN"] != "x" {
		t.Errorf("build = %+v", b)
	}
	if notes := strings.Join(got.Notes, "\n"); !strings.Contains(notes, "missing.env") || !strings.Contains(notes, "build.cache_from") {
		t.Errorf("notes = %q", notes)
	}
}

func TestResolveRepoLeavesPlainFileUntouched(t *testing.T) {
	const body = "# kept\nservices:\n  web:\n    image: nginx\n    volumes: [data:/data]\n"
	got, err := resolveIn(repoCheckout(t, map[string]string{"docker/compose.yml": body}), body, nil)
	if err != nil || string(got.Body) != body || len(got.Builds) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestResolveRepoRefusesUnsafeReferences(t *testing.T) {
	outside := repoCheckout(t, map[string]string{"host-secret": "topsecret"})
	root := repoCheckout(t, map[string]string{"docker/dir/a": "a", "docker/bin": "a\x00b", "docker/big": strings.Repeat("x", 70*1024)})
	if err := os.Symlink(filepath.Join(outside, "host-secret"), filepath.Join(root, "docker/link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "docker/linkdir")); err != nil {
		t.Fatal(err)
	}
	vol := func(src string) string {
		return "services:\n  web:\n    image: nginx\n    volumes: [\"" + src + ":/etc/x\"]\n"
	}
	bld := func(s string) string { return "services:\n  web:\n    build: " + s + "\n" }
	cases := map[string]struct{ body, want string }{
		"parent escape":      {vol("../../etc/passwd"), "inside the repository"},
		"symlink escape":     {vol("./link"), "not found in the repository"},
		"symlink dir escape": {vol("./linkdir/host-secret"), "not found in the repository"},
		"directory":          {vol("./dir"), "is a directory"},
		"missing":            {vol("./nope"), "not found in the repository"},
		"binary":             {vol("./bin"), "text file"},
		"too big":            {vol("./big"), "byte limit"},
		"config absolute":    {"services:\n  web:\n    image: nginx\nconfigs:\n  a: {file: /etc/passwd}\n", "inside the repository"},
		"env escape":         {"services:\n  web:\n    image: nginx\n    env_file: ../../x\n", "inside the repository"},
		"kernel target":      {"services:\n  web:\n    image: nginx\n    volumes: [\"./dir/a:/proc/x\"]\n", "cannot hold a file"},
		"context escape":     {bld("../.."), "inside the repository"},
		"context absolute":   {bld("/etc"), "inside the repository"},
		"context url":        {bld("https://example.com/r.git"), "not a URL"},
		"dockerfile escape":  {bld("{context: ., dockerfile: ../../Dockerfile}"), "inside the repository"},
		"privileged":         {bld("{context: ., privileged: true}"), "build.privileged: not supported"},
		"ssh":                {bld("{context: ., ssh: [default]}"), "build.ssh: not supported"},
		"secrets":            {bld("{context: ., secrets: [a]}"), "build.secrets: not supported"},
		"network":            {bld("{context: ., network: host}"), "build.network: not supported"},
		"unset arg":          {bld("{context: ., args: {A: \"${NOPE}\"}}"), "not set on the app"},
		"generated arg":      {bld("{context: ., args: {A: \"${SERVICE_PASSWORD_DB}\"}}"), "SERVICE_ values"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := resolveIn(root, tc.body, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "topsecret") {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
