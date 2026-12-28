package imageupdate

import "testing"

func TestRewriteImagesKeepsTheRestOfTheFile(t *testing.T) {
	in := "# head\nservices:\n  web:\n    image: \"nginx:1.25-alpine\" # pinned\n  db:\n    image: postgres:16\n"
	out, err := RewriteImages([]byte(in), map[string]string{"web": "nginx:1.27-alpine"})
	if err != nil {
		t.Fatal(err)
	}
	want := "# head\nservices:\n  web:\n    image: \"nginx:1.27-alpine\" # pinned\n  db:\n    image: postgres:16\n"
	if string(out) != want {
		t.Fatalf("got %q", out)
	}
	if _, err := RewriteImages([]byte(in), map[string]string{"gone": "x"}); err == nil {
		t.Fatal("want an error for an unknown service")
	}
}

func TestStackCandidates(t *testing.T) {
	tags := []string{"1.25-alpine", "1.27-alpine", "2.0-alpine", "1.28", "1.27.1-alpine", "latest"}
	same, next := StackCandidates(tags, "1.25-alpine")
	if same != "1.27-alpine" || next != "2.0-alpine" {
		t.Fatalf("same=%q next=%q", same, next)
	}
	if same, next = StackCandidates(tags, "latest"); same != "" || next != "" {
		t.Fatalf("latest: same=%q next=%q", same, next)
	}
}

func TestSplitJoinImage(t *testing.T) {
	for _, ref := range []string{"nginx", "host:5000/a/b:1.0", "nginx:1@sha256:abc"} {
		repo, tag, digest := SplitImage(ref)
		if got := JoinImage(repo, tag, digest); got != ref {
			t.Errorf("round trip %q = %q", ref, got)
		}
	}
}
