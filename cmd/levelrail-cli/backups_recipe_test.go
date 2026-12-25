package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const recipeTestJSON = `{"template_id":"nextcloud","template_name":"Nextcloud","state":"available","excludes":[{"path":"previews","kind":"thumbnails"}],"pre_hook":"occ on","post_hook":"occ off","pause":false,"after_restore":["nextcloud_maintenance"],"proposed":{"excludes":["mine","previews"],"pre_hook":"occ on","post_hook":"occ off","quiesce":""},"fingerprint":"abc123"}`

func TestRun_BackupsVolumesRecipe(t *testing.T) {
	var put map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/cloud/volumes/data/backup-policy" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&put)
			_ = json.NewEncoder(w).Encode(put)
			return
		}
		_, _ = io.WriteString(w, `{"retain_daily":4,"excludes":["mine"],"recipe":`+recipeTestJSON+`}`)
	}))
	defer srv.Close()
	call := func(extra ...string) (int, string) {
		var stdout, stderr bytes.Buffer
		args := append([]string{"backups", "volumes", "recipe", "cloud", "data", "--api-url", srv.URL}, extra...)
		code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
		return code, stdout.String()
	}

	code, out := call()
	if code != exitOK || put != nil || !strings.Contains(out, "occ on") || !strings.Contains(out, "occ off") || !strings.Contains(out, "--apply abc123") {
		t.Fatalf("show = %d %q, saved %v", code, out, put)
	}
	if code, _ := call("--apply", "stale"); code != exitValidation || put != nil {
		t.Fatalf("stale apply = %d, saved %v", code, put)
	}
	if code, out := call("--apply", "abc123"); code != exitOK || put["pre_hook"] != "occ on" || put["retain_daily"] != float64(4) || put["recipe"] != nil {
		t.Fatalf("apply = %d %q, saved %v", code, out, put)
	}
	if ex, _ := put["excludes"].([]any); len(ex) != 2 {
		t.Fatalf("excludes = %v", put["excludes"])
	}
}

func TestRun_BackupsProtectRecipe(t *testing.T) {
	var body struct {
		Recipes []map[string]string `json:"recipes"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		item := `"action":"schedule","kind":"volume","app_name":"cloud","name":"data"`
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `{"applied":true,"items":[{`+item+`,"status":"created","recipe_status":"failed","recipe_reason":"changed"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"applied":false,"items":[{`+item+`,"status":"planned","recipe":`+recipeTestJSON+`}]}`)
	}))
	defer srv.Close()
	call := func(extra ...string) (int, string) {
		var stdout, stderr bytes.Buffer
		code := run("levelrail-cli-test", append([]string{"backups", "protect", "--api-url", srv.URL}, extra...), &stdout, &stderr, envMap())
		return code, stdout.String()
	}
	if code, out := call("--dry-run"); code != exitOK || !strings.Contains(out, "occ on") || !strings.Contains(out, "--recipe cloud/data=abc123") {
		t.Fatalf("plan = %d %q", code, out)
	}
	if code, _ := call("--recipe", "cloud"); code != exitValidation {
		t.Fatalf("bad recipe flag = %d", code)
	}
	code, out := call("--recipe", "cloud/data=abc123")
	if code != exitCheckFailed || len(body.Recipes) != 1 || body.Recipes[0]["fingerprint"] != "abc123" || !strings.Contains(out, "changed") {
		t.Fatalf("apply = %d %q, sent %v", code, out, body.Recipes)
	}
}
