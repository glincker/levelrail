package api

import (
	"strings"
	"testing"
)

func TestIssueTextMasksSecretsAndBoundsTitle(t *testing.T) {
	title, body := issueText(strings.Repeat("x", 500), []string{"password=hunter2secret"})
	if len([]rune(title)) > issueTitleMax {
		t.Fatalf("title not bounded: %d", len(title))
	}
	if strings.Contains(body, "hunter2secret") {
		t.Fatalf("secret sent out: %q", body)
	}
	if actionItemRef("i1", "a") == actionItemRef("i1", "b") {
		t.Fatal("different items must not share a ref")
	}
}
