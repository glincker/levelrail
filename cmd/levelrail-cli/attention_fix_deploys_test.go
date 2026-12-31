package main

import (
	"slices"
	"strings"
	"testing"
)

func TestAttentionFixDeployKinds(t *testing.T) {
	routes := map[string]string{
		"GET /api/v1/attention/feed": `{"items":[
{"id":"i","kind":"deploy_interrupted","subject":"web","params":{"app":"web","deploy":"d1"}},
{"id":"s","kind":"scheduled_deploy_missed","subject":"web","params":{"app":"web","scheduled_deploy_id":"s1"}},
{"id":"p","kind":"preview_stuck","subject":"web","params":{"app":"web"}},
{"id":"x","kind":"deploy_interrupted","subject":"web"}]}`,
		"GET /api/v1/apps/web":                      `{"name":"web","image":"web:1"}`,
		"GET /api/v1/apps/web/deploys/d1":           `{"id":"d1","image":"web:2"}`,
		"GET /api/v1/apps/web/scheduled-deploys/s1": `{"id":"s1","image":"web:3"}`,
		"GET /api/v1/apps/web/previews":             `[{"pr_number":4,"status":"failed"},{"pr_number":5,"status":"running"}]`,
		"POST /api/v1/apps/web/deploys":             `{"name":"web","deploy_id":"d9"}`,
		"POST /api/v1/apps/web/previews/4/redeploy": `{}`,
	}
	for _, tc := range []struct{ id, write, shows string }{
		{"i", "POST /api/v1/apps/web/deploys", "web:2"},
		{"s", "POST /api/v1/apps/web/deploys", "web:3"},
		{"p", "POST /api/v1/apps/web/previews/4/redeploy", "4"},
	} {
		code, _, errOut, writes := fixRun(t, routes, tc.id, "--yes")
		if code != exitOK || !slices.Equal(writes, []string{tc.write}) || !strings.Contains(errOut, tc.shows) {
			t.Errorf("%s: code %d writes %v err %q", tc.id, code, writes, errOut)
		}
		if code, _, _, writes := fixRun(t, routes, tc.id); code == exitOK || len(writes) != 0 {
			t.Errorf("%s without --yes: code %d writes %v", tc.id, code, writes)
		}
	}
	if code, _, errOut, writes := fixRun(t, routes, "x", "--yes"); code != exitValidation || len(writes) != 0 || !strings.Contains(errOut, "carries no") {
		t.Errorf("missing params: code %d writes %v err %q", code, writes, errOut)
	}
	routes["POST /api/v1/apps/web/deploys"] = `{"pending_approval":{"id":"a1"}}`
	if code, out, _, _ := fixRun(t, routes, "i", "--yes"); code != exitOK || !strings.Contains(out, "approve") {
		t.Errorf("held for approval: code %d out %q", code, out)
	}
}
