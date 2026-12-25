package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_ContainersAfterRestore(t *testing.T) {
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			raw, _ := json.Marshal(body)
			posts = append(posts, strings.TrimPrefix(r.URL.Path, "/api/v1/system/after-restore")+" "+string(raw))
		}
		_ = json.NewEncoder(w).Encode(apiclient.AfterRestoreReview{State: "open", ReviewID: "r1", Undecided: 1, Items: []apiclient.AfterRestoreItem{
			{Name: "newer-1", ContainerID: "c1", Image: "img:1", DetailsKnown: true, Volumes: []apiclient.AfterRestoreVolume{{Type: "volume", Source: "data", Target: "/data"}}},
			{Name: "app-shop-1", ContainerID: "c4", App: "shop", Main: true, Reason: "service_deleted", Image: "shop:1", DetailsKnown: true, Ports: []int{8080}, Kept: true,
				VariableNames: []string{"KEY", "MODE", "PATH"}, Volumes: []apiclient.AfterRestoreVolume{{Type: "volume", Source: "app-shop-data", Target: "/data"}}},
			{Name: "twin", ContainerID: "c2", Kept: true}, {Name: "twin", ContainerID: "c3", ServerID: "n2", Kept: true},
		}, EndedMoves: []apiclient.AfterRestoreMove{{Kind: "app", Name: "blog", ToServerID: "n2", Stopped: true}}})
	}))
	defer srv.Close()
	run := func(args ...string) []string {
		return append(append([]string{"containers", "after-restore"}, args...), "--api-url", srv.URL)
	}

	stdout, _ := runCLIExpectOK(t, run("list"))
	if !strings.Contains(stdout, "newer-1") || !strings.Contains(stdout, "data:/data") || !strings.Contains(stdout, "undecided") || !strings.Contains(stdout, "move of app blog from local to n2, it stays stopped") {
		t.Errorf("list = %q", stdout)
	}
	for name, args := range map[string][]string{
		"remove without the name":  run("remove", "newer-1"),
		"two servers, no --server": run("remove", "twin", "--confirm", "twin"),
		"keep without a target":    run("keep"),
		"take back a helper":       run("take-back", "newer-1", "--yes"),
		"take back, no values":     run("take-back", "app-shop-1", "--yes", "--env", "MODE=a"),
	} {
		var out, errOut strings.Builder
		if code := runContainersAfterRestore("levelrail-cli", args[2:], &out, &errOut, func(string) (string, bool) { return "", false }); code == exitOK {
			t.Errorf("%s: exit 0, want a refusal", name)
		}
	}
	if len(posts) != 0 {
		t.Fatalf("refused commands sent %v", posts)
	}

	plan, _ := runCLIExpectOK(t, run("take-back", "app-shop-1"))
	if !strings.Contains(plan, "values needed: KEY, MODE, PATH") || !strings.Contains(plan, "data:/data") || len(posts) != 0 {
		t.Fatalf("plan = %q, sent %v, want only a plan", plan, posts)
	}
	runCLIExpectOK(t, run("take-back", "app-shop-1", "--yes", "--env", "MODE=a=b", "--secret", "KEY=v", "--skip-env", "PATH"))
	if len(posts) != 1 {
		t.Fatalf("sent %v, want one create", posts)
	}
	for _, part := range []string{"/api/v1/apps ", `"name":"shop"`, `"image":"shop:1"`, `"port":8080`, `"env":{"MODE":"a=b"}`, `"secrets":{"KEY":"v"}`, `"volumes":[{"container_path":"/data","name":"data"}]`} {
		if !strings.Contains(posts[0], part) {
			t.Errorf("create %s has no %s", posts[0], part)
		}
	}
	posts = nil

	runCLIExpectOK(t, run("remove", "newer-1", "--confirm", "newer-1"))
	runCLIExpectOK(t, run("keep", "--all"))
	runCLIExpectOK(t, run("done"))
	want := []string{
		`/containers/newer-1/remove {"confirm":"newer-1","container_id":"c1","server_id":""}`,
		`/keep {"items":[{"container_id":"c1","name":"newer-1","server_id":""}]}`,
		`/done {"review_id":"r1"}`,
	}
	if strings.Join(posts, "\n") != strings.Join(want, "\n") {
		t.Errorf("sent %q, want %q", posts, want)
	}
}
