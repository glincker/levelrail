package diagnose

import (
	"strings"
	"testing"
)

func TestGitSourceCauses(t *testing.T) {
	for text, want := range map[string]string{
		`webhook: fetch "https://u:s3cret@github.com/a/b.git" at "main": sourcecache: fetch github.com: authentication required`: "Git host refused the login",
		`sourcecache: fetch github.com: repository not found`:                                                                    "Repository not found",
		`webhook: fetch "https://github.com/a/b.git" at "gone": commit not found: gone`:                                          "Branch or commit not found",
	} {
		c := ruleImagePull(Input{}, []line{{source: "deploy_error", text: text}})
		if c == nil || c.Code != CauseGitSourceFailed || c.Title != want {
			t.Errorf("%q: cause = %+v, want %q", text, c, want)
			continue
		}
		if strings.Contains(c.Evidence[0].Excerpt, "s3cret") {
			t.Errorf("evidence leaked credentials: %q", c.Evidence[0].Excerpt)
		}
	}
}

func TestGitSourceLeavesImagePull(t *testing.T) {
	c := ruleImagePull(Input{}, []line{{source: "deploy_error", text: "docker: pull image x: unauthorized: authentication required"}})
	if c == nil || c.Code != CauseImagePullFailed {
		t.Fatalf("cause = %+v, want %s", c, CauseImagePullFailed)
	}
}
