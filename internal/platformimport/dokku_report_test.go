package platformimport

import (
	"context"
	"strings"
	"testing"
)

const dokkuTwoAppDump = `=====> My Apps
blog
api
$ dokku config:export blog
export LOG_LEVEL='info'
export DOKKU_APP_TYPE='herokuish'
export GIT_REV='abc123'
export SECRET_KEY='s3cr3t'
=====> blog domains information
       Domains app enabled:           true
       Domains app vhosts:            blog.example.com blog.dokku.me
       Domains global enabled:        true
       Domains global vhosts:         dokku.me
=====> blog ports information
       Ports map:                     http:80:5000 https:443:5000
=====> blog storage information
       Storage build mounts:
       Storage deploy mounts:         -v /var/lib/dokku/data/storage/blog:/app/uploads
       Storage run mounts:            -v /var/lib/dokku/data/storage/blog:/app/uploads
=====> blog ps information
       Deployed:                      true
       web: 2
       worker=1
=====> blog builder information
       Builder computed selected:     herokuish
=====> blog git information
       Git deploy branch:             main
=====> blog letsencrypt information
       Letsencrypt active:            true
=====> api builder information
       Builder computed selected:     dockerfile
=====> api git information
       Git deploy branch:             master
       Git source image:              ghcr.io/acme/api:1.2
=====> api ports information
       Ports map:                     http:80:8080
$ dokku postgres:links blogdb
blog
`

func TestDokkuReportSource(t *testing.T) {
	d, err := DokkuEnvSource{Data: dokkuTwoAppDump}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 2 {
		t.Fatalf("apps = %d", len(d.Apps))
	}
	byName := map[string]App{}
	for _, a := range d.Apps {
		byName[a.Name] = a
	}
	blog, api := byName["blog"], byName["api"]

	cases := []struct {
		name string
		ok   bool
	}{
		{"domains drop default suffix", len(blog.Domains) == 1 && blog.Domains[0] == "blog.example.com"},
		{"port from http mapping", blog.Port == 5000 && api.Port == 8080},
		{"storage mount", len(blog.Volumes) == 1 && blog.Volumes[0].ContainerPath == "/app/uploads" && strings.HasPrefix(blog.Volumes[0].HostPath, "/var/lib/dokku")},
		{"web scale", blog.Replicas == 2},
		{"builder", blog.BuildPack == "herokuish" && api.BuildMethod == "dockerfile"},
		{"git branch", blog.GitBranch == "main" && blog.Kind == SourceGit},
		{"image wins over branch", api.Image == "ghcr.io/acme/api:1.2" && api.Kind == SourceImage && api.GitBranch == ""},
		{"env filtered", len(blog.Env) == 2 && blog.Env[0].Key == "LOG_LEVEL" && blog.Env[1].Key == "SECRET_KEY" && blog.Env[1].Secret},
		{"postgres link", len(d.Databases) == 1 && d.Databases[0].Engine == "postgres" && d.Databases[0].Name == "blogdb"},
		{"unmappable items become notes", hasNote(blog, "letsencrypt") && len(blog.Processes) == 1 && blog.Processes[0] == (Process{Name: "worker", Replicas: 1}) && hasNote(blog, "host paths")},
	}
	for _, c := range cases {
		if !c.ok {
			t.Errorf("%s failed: blog=%+v api=%+v dbs=%+v", c.name, blog, api, d.Databases)
		}
	}
}

func hasNote(a App, frag string) bool {
	for _, n := range a.Notes {
		if strings.Contains(n.Reason, frag) {
			return true
		}
	}
	return false
}

func TestDokkuEnvOnlyDumpUnchanged(t *testing.T) {
	d, err := DokkuEnvSource{AppName: "blog", Data: "FOO=bar\nDOKKU_APP_TYPE=herokuish\nGIT_REV=x\n"}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 1 || len(d.Apps[0].Env) != 1 || d.Apps[0].Env[0].Key != "FOO" || len(d.Apps[0].Notes) != 1 || d.Apps[0].Kind != SourceUnknown {
		t.Fatalf("env-only dump changed: %+v", d.Apps)
	}
}
