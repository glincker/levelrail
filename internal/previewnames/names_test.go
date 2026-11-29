package previewnames

import (
	"errors"
	"strings"
	"testing"
)

func TestPreviewNameLabelLimit(t *testing.T) {
	long := strings.Repeat("a", 80)
	other := strings.Repeat("a", 79) + "b"
	cases := []struct {
		name string
		in   Input
	}{
		{"pr long app", Input{App: long, Number: 123, Style: StylePR}},
		{"branch long app", Input{App: long, Number: 5, Branch: "feat/login", Style: StyleBranch}},
		{"branch long branch", Input{App: "web", Number: 5, Branch: strings.Repeat("b", 90), Style: StyleBranch}},
		{"readable long app", Input{App: long, Number: 9, Style: StyleReadable}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Label(c.in)
			if len(got) > MaxLabelLen || got == "" {
				t.Fatalf("len %d: %q", len(got), got)
			}
			if strings.HasPrefix(got, "-") || strings.HasSuffix(got, "-") || strings.Contains(got, "--") {
				t.Fatalf("bad hyphens: %q", got)
			}
		})
	}
	a := Label(Input{App: long, Number: 123, Style: StylePR})
	b := Label(Input{App: other, Number: 123, Style: StylePR})
	if a == b {
		t.Fatalf("long names truncated to the same label %q", a)
	}
	if !strings.HasSuffix(a, "-pr-123") {
		t.Fatalf("pull request part was cut: %q", a)
	}
	if got := Label(Input{App: "web", Number: 7, Style: StylePR}); got != "web-pr-7" {
		t.Fatalf("default style changed: %q", got)
	}
}

func TestPreviewNameSlugging(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Feature/Login_Page", "feature-login-page"},
		{"  --Hello  World--  ", "hello-world"},
		{"a//b", "a-b"},
		{"###", ""},
		{"UPPER", "upper"},
	}
	for _, c := range cases {
		if got := Slug(c.in); got != c.want {
			t.Errorf("Slug(%q)=%q want %q", c.in, got, c.want)
		}
	}
	if got := Label(Input{App: "My App", Number: 3, Branch: "Fix/Bug #4", Style: StyleBranch}); got != "my-app-fix-bug-4" {
		t.Fatalf("branch label %q", got)
	}
	if got := Label(Input{App: "web", Number: 3, Branch: "###", Style: StyleBranch}); got != "web-pr-3" {
		t.Fatalf("empty branch should fall back to pr style: %q", got)
	}
}

func TestPreviewNameReservedLabels(t *testing.T) {
	pol := Policy{Reserved: DefaultReserved(), DashboardLabel: "levelrail"}
	cases := []struct {
		label string
		want  string
	}{
		{"www", "www-preview"},
		{"api", "api-preview"},
		{"mail", "mail-preview"},
		{"admin", "admin-preview"},
		{"dashboard", "dashboard-preview"},
		{"levelrail", "levelrail-preview"},
		{"Levelrail", "levelrail-preview"},
		{"web-pr-1", "web-pr-1"},
	}
	for _, c := range cases {
		if got := pol.avoidReserved(c.label); got != c.want {
			t.Errorf("avoidReserved(%q)=%q want %q", c.label, got, c.want)
		}
	}
	got, err := Assign(Input{App: "www", Number: 1, Style: StyleBranch, Branch: ""}, pol, func(string) bool { return false })
	if err != nil || got != "www-pr-1" {
		t.Fatalf("got %q %v", got, err)
	}
	got, err = Assign(Input{App: "api", Branch: "x", Style: StyleBranch, Number: 1}, Policy{Reserved: []string{"api-x"}}, func(string) bool { return false })
	if err != nil || got != "api-x-preview" {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestPreviewNameCollisionSuffix(t *testing.T) {
	taken := map[string]bool{"web-pr-4": true, "web-pr-4-2": true}
	got, err := Assign(Input{App: "web", Number: 4, Style: StylePR}, Policy{MaxAttempts: 9}, func(l string) bool { return taken[l] })
	if err != nil || got != "web-pr-4-3" {
		t.Fatalf("got %q %v", got, err)
	}
	long := Input{App: strings.Repeat("a", 80), Number: 4, Style: StylePR}
	base := Label(long)
	got, err = Assign(long, Policy{MaxAttempts: 9}, func(l string) bool { return l == base })
	if err != nil || len(got) > MaxLabelLen || !strings.HasSuffix(got, "-2") {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestPreviewNameCollisionLimit(t *testing.T) {
	calls := 0
	_, err := Assign(Input{App: "web", Number: 4, Style: StylePR}, Policy{MaxAttempts: 3}, func(string) bool { calls++; return true })
	var nf *NoFreeNameError
	if !errors.As(err, &nf) {
		t.Fatalf("want NoFreeNameError, got %v", err)
	}
	if nf.Base != "web-pr-4" || nf.Attempts != 3 || calls != 4 {
		t.Fatalf("err %+v calls %d", nf, calls)
	}
	if !strings.Contains(err.Error(), "web-pr-4") {
		t.Fatalf("message lacks the name: %v", err)
	}
	if _, err := Assign(Input{App: "web", Number: 1, Style: StylePR}, Policy{}, func(l string) bool { return l == "web-pr-1" }); err == nil {
		t.Fatal("zero attempts must not suffix")
	}
}

func TestPreviewNameStableAcrossPushes(t *testing.T) {
	pol := Policy{MaxAttempts: 9}
	taken := func(l string) bool { return l == "web-pr-4" }
	first, err := Resolve("", Input{App: "web", Number: 4, Style: StylePR}, pol, taken)
	if err != nil || first != "web-pr-4-2" {
		t.Fatalf("first %q %v", first, err)
	}
	// Same preview later: its own stored name counts as taken, and the style changed.
	selfTaken := func(l string) bool { return l == "web-pr-4" || l == first }
	again, err := Resolve(first, Input{App: "web", Number: 4, Style: StyleReadable, Branch: "x"}, pol, selfTaken)
	if err != nil || again != first {
		t.Fatalf("not stable: %q %v", again, err)
	}
}

func TestPreviewNameReadableDeterministic(t *testing.T) {
	in := Input{App: "shop", Number: 12, Style: StyleReadable}
	a, b := Label(in), Label(in)
	if a != b {
		t.Fatalf("not deterministic: %q %q", a, b)
	}
	if !strings.HasPrefix(a, "shop-") || strings.Count(a, "-") != 2 {
		t.Fatalf("shape %q", a)
	}
	seen := map[string]bool{}
	for n := 1; n <= 40; n++ {
		seen[Label(Input{App: "shop", Number: n, Style: StyleReadable})] = true
	}
	if len(seen) < 30 {
		t.Fatalf("only %d distinct names for 40 numbers", len(seen))
	}
	if Label(Input{App: "shop", Number: 13, Style: StyleReadable}) == a {
		t.Fatal("different pull requests share a name")
	}
}

func TestPreviewNameHost(t *testing.T) {
	if got := Host("web-pr-1", "Preview.Example.com."); got != "web-pr-1.preview.example.com" {
		t.Fatalf("got %q", got)
	}
	if got := Host("web-pr-1", ""); got != "" {
		t.Fatalf("empty domain gave %q", got)
	}
}

func TestPreviewNameBranchCannotEqualPRLabel(t *testing.T) {
	got := Label(Input{App: "web", Number: 5, Branch: "pr-12", Style: StyleBranch})
	if got == Label(Input{App: "web", Number: 12, Style: StylePR}) {
		t.Fatalf("branch label %q equals the label of pull request 12", got)
	}
	if got := Label(Input{App: "web", Branch: "feat/x", Style: StyleBranchDeploy}); got != "web-br-feat-x" {
		t.Fatalf("branch deploy label %q lost the -br- infix", got)
	}
}

func TestPreviewNameReservedSuffixAndNumberedChecked(t *testing.T) {
	p := Policy{Reserved: []string{"web-pr-1", "web-pr-1-preview", "web-pr-1-2"}, MaxAttempts: 3}
	got, err := Assign(Input{App: "web", Number: 1, Style: StylePR}, p, func(string) bool { return false })
	if err != nil || got != "web-pr-1-preview-preview" {
		t.Fatalf("got %q err %v, want the suffix applied twice", got, err)
	}
	p = Policy{Reserved: []string{"web-pr-1-2"}, MaxAttempts: 3}
	got, err = Assign(Input{App: "web", Number: 1, Style: StylePR}, p, func(l string) bool { return l == "web-pr-1" })
	if err != nil || got != "web-pr-1-3" {
		t.Fatalf("got %q err %v, want the reserved numbered variant skipped", got, err)
	}
}

func TestPreviewNameTrimKeepsPRNumberApart(t *testing.T) {
	base := strings.Repeat("a", 52) + "-pr-12"
	p := Policy{MaxAttempts: 3}
	got, err := Assign(Input{App: strings.Repeat("a", 60), Number: 12, Style: StylePR}, p, func(l string) bool {
		return l == Label(Input{App: strings.Repeat("a", 60), Number: 12, Style: StylePR})
	})
	if err != nil || len(got) > MaxLabelLen || strings.HasSuffix(got, "-pr-1") {
		t.Fatalf("got %q err %v (base %q)", got, err, base)
	}
}
