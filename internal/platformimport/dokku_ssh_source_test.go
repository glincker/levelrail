package platformimport

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fixtureDokku struct{ ran [][]string }

func (f *fixtureDokku) RunDokku(_ context.Context, args []string) ([]byte, error) {
	f.ran = append(f.ran, args)
	name := strings.ReplaceAll(strings.Join(args, "_"), ":", "-") + ".txt"
	b, err := fs.ReadFile(os.DirFS(filepath.Join("testdata", "dokku_ssh")), name)
	if err != nil {
		return nil, errors.New("not recorded")
	}
	return b, nil
}

func TestDokkuSSHSourcePlan(t *testing.T) {
	r := &fixtureDokku{}
	d, err := DokkuSSHSource{Runner: r}.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Apps) != 1 || len(d.Databases) != 1 {
		t.Fatalf("apps=%d dbs=%d", len(d.Apps), len(d.Databases))
	}
	a := d.Apps[0]
	secrets := 0
	for _, e := range a.Env {
		if e.Secret {
			secrets++
		}
	}
	ok := a.Name == "blog" && len(a.Domains) == 1 && a.Domains[0] == "blog.example.com" &&
		a.Port == 5000 && len(a.Volumes) == 1 && a.Replicas == 2 && secrets >= 1 &&
		d.Databases[0].Engine == "postgres" && d.Databases[0].Name == "blogdb" &&
		hasNote(a, "linked database data") && len(a.Processes) == 1 && a.Processes[0].Name == "worker" && hasNote(a, "letsencrypt")
	if !ok {
		t.Fatalf("mapping wrong: %+v dbs=%+v", a, d.Databases)
	}
	for _, args := range r.ran {
		if args[0] == "config:set" || strings.Contains(strings.Join(args, " "), ";") {
			t.Fatalf("unexpected command %v", args)
		}
	}
	// A secret value must never appear in a dry run plan.
	plan := BuildPlan(d, PlanOptions{})
	js, _ := json.Marshal(plan)
	if strings.Contains(string(js), "fixture-not-real") {
		t.Fatal("secret value leaked into plan text")
	}
}

func TestDokkuSSHSourceRejectsBadName(t *testing.T) {
	_, err := DokkuSSHSource{Runner: &fixtureDokku{}, Apps: []string{"blog; rm -rf /"}}.Discover(context.Background())
	if err == nil {
		t.Fatal("expected invalid name error")
	}
}
