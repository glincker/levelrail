package pipeline

import (
	"strings"
	"testing"
)

const (
	zeroSHA = "0000000000000000000000000000000000000000"
	sha1x   = "1111111111111111111111111111111111111111"
)

func hdr(kv ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestParseForgeDelivery(t *testing.T) {
	ghBranch := `{"ref":"refs/heads/main","before":"` + zeroSHA + `","after":"` + sha1x + `","deleted":false,"repository":{"full_name":"o/r"}}`
	glBranch := `{"object_kind":"push","ref":"refs/heads/release/1.2","checkout_sha":"` + sha1x + `","after":"` + sha1x + `"}`
	glDeleted := `{"object_kind":"push","ref":"refs/heads/gone","checkout_sha":null,"after":"` + zeroSHA + `"}`
	giteaTag := `{"ref":"refs/tags/v1.4.0","after":"` + sha1x + `","repository":{"full_name":"o/r"}}`
	cases := []struct {
		name    string
		h       func(string) string
		body    string
		forge   string
		branch  string
		tag     string
		ignored string
	}{
		{"github branch", hdr("X-GitHub-Event", "push"), ghBranch, ForgeGitHub, "main", "", ""},
		{"gitlab branch", hdr("X-Gitlab-Event", "Push Hook"), glBranch, ForgeGitLab, "release/1.2", "", ""},
		{"gitea tag", hdr("X-Gitea-Event", "push", "X-GitHub-Event", "push"), giteaTag, ForgeGitea, "", "v1.4.0", ""},
		{"gogs push", hdr("X-Gogs-Event", "push"), ghBranch, ForgeGitea, "main", "", ""},
		{"github ping", hdr("X-GitHub-Event", "ping"), `{"zen":"x"}`, ForgeGitHub, "", "", "events do not start runs"},
		{"gitlab merge request", hdr("X-Gitlab-Event", "Merge Request Hook"), `{}`, ForgeGitLab, "", "", "events do not start runs"},
		{"gitlab deleted branch", hdr("X-Gitlab-Event", "Push Hook"), glDeleted, ForgeGitLab, "", "", "deleted"},
		{"github deleted flag", hdr("X-GitHub-Event", "push"), `{"ref":"refs/heads/x","after":"` + sha1x + `","deleted":true}`, ForgeGitHub, "", "", "deleted"},
		{"other ref", hdr("X-GitHub-Event", "push"), `{"ref":"refs/notes/commits","after":"` + sha1x + `"}`, ForgeGitHub, "", "", "not a branch or a tag"},
		{"bad json", hdr("X-GitHub-Event", "push"), `{nope`, ForgeGitHub, "", "", "not readable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ParseForgeDelivery(c.h, []byte(c.body))
			if got.Forge != c.forge {
				t.Fatalf("forge = %q, want %q", got.Forge, c.forge)
			}
			if c.ignored != "" {
				if got.Push != nil || !strings.Contains(got.Ignored, c.ignored) {
					t.Fatalf("want ignored %q, got %+v", c.ignored, got)
				}
				return
			}
			if got.Push == nil || got.Push.Branch != c.branch || got.Push.Tag != c.tag || got.Push.SHA != sha1x {
				t.Fatalf("push = %+v", got.Push)
			}
		})
	}
	if got := ParseForgeDelivery(hdr(), []byte(`{"ref":"main"}`)); got.Forge != "" || got.Push != nil || got.Ignored != "" {
		t.Fatalf("a delivery with no forge header must be left alone: %+v", got)
	}
}

func TestWebhookTriggerAccepts(t *testing.T) {
	branch := PushRef{Branch: "release/2", Ref: "refs/heads/release/2"}
	tag := PushRef{Tag: "v1.0.0", Ref: "refs/tags/v1.0.0"}
	cases := []struct {
		name string
		w    *WebhookTrigger
		p    PushRef
		want bool
	}{
		{"no filters branch", &WebhookTrigger{}, branch, true},
		{"no filters tag", &WebhookTrigger{}, tag, true},
		{"branch match", &WebhookTrigger{Branches: StringList{"release/*"}}, branch, true},
		{"branch miss", &WebhookTrigger{Branches: StringList{"main"}}, branch, false},
		{"tags only skips branch", &WebhookTrigger{Tags: StringList{"v*"}}, branch, false},
		{"tag match", &WebhookTrigger{Tags: StringList{"v*"}}, tag, true},
		{"tag miss", &WebhookTrigger{Tags: StringList{"rc-*"}}, tag, false},
		{"branches only skips tag", &WebhookTrigger{Branches: StringList{"main"}}, tag, false},
	}
	for _, c := range cases {
		if ok, why := c.w.Accepts(c.p); ok != c.want || (!ok && why == "") {
			t.Errorf("%s: got %v (%q), want %v", c.name, ok, why, c.want)
		}
	}
}

func TestWebhookTriggerFiltersParseFromYAML(t *testing.T) {
	def, issues := Validate([]byte("version: 1\nname: ci\non:\n  webhook:\n    branches: [main, 'release/*']\n    tags: v*\njobs:\n  t:\n    image: alpine\n    steps:\n      - run: echo hi\n"))
	if len(issues) > 0 || def.On.Webhook == nil || len(def.On.Webhook.Branches) != 2 || len(def.On.Webhook.Tags) != 1 {
		t.Fatalf("issues=%v webhook=%+v", issues, def.On.Webhook)
	}
}
