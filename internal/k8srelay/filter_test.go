package k8srelay

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestFilterGolden(t *testing.T) {
	cases := []struct {
		name   string
		force  bool
		leaked []string
	}{
		{"secret", true, []string{"c2VjcmV0", "hunter2", "YWRtaW4="}},
		{"secretlist", false, []string{"dg==", `"v"`}},
		{"pod", false, []string{"hunter2", "abcdefghijklmnop", "eyJhbGci", `"abc"`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join("testdata", tc.name+"_in.json"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := FilterJSON(in, tc.force)
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range tc.leaked {
				if bytes.Contains(got, []byte(l)) {
					t.Errorf("output still contains %q: %s", l, got)
				}
			}
			golden := filepath.Join("testdata", tc.name+"_out.golden")
			if *update {
				if err := os.WriteFile(filepath.Clean(golden), append(got, '\n'), 0o600); err != nil { //nolint:gosec // test-only golden path
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(filepath.Clean(golden))
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(string(want)) != string(got) {
				t.Errorf("golden mismatch\n got: %s\nwant: %s", got, want)
			}
		})
	}
}

func TestFilterKeepsReferencesAndNumbers(t *testing.T) {
	got, err := FilterJSON([]byte(`{"spec":{"secretName":"s","big":12345678901234567890,"automountServiceAccountToken":false}}`), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"secretName":"s"`, `12345678901234567890`, `"automountServiceAccountToken":false`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("lost %s in %s", want, got)
		}
	}
}

func TestFilterDropsLastAppliedOnEveryKind(t *testing.T) {
	in := `{"kind":"Deployment","metadata":{"name":"d","annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{\"env\":\"x\"}","keep":"1"}}}`
	got, err := FilterJSON([]byte(in), false)
	if err != nil || strings.Contains(string(got), "last-applied") || !strings.Contains(string(got), `"keep":"1"`) {
		t.Fatalf("%s %v", got, err)
	}
}

func TestFilterFailsClosed(t *testing.T) {
	for _, in := range []string{`not json`, `{"a":1} {"b":2}`, ``} {
		if _, err := FilterJSON([]byte(in), false); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestFilterText(t *testing.T) {
	got := FilterText("auth Bearer abcdefghijkl and eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4eHh4eHh4In0.sig done")
	if strings.Contains(got, "abcdefghijkl") || strings.Contains(got, "eyJhbGci") || !strings.Contains(got, "done") {
		t.Fatalf("got %q", got)
	}
}
