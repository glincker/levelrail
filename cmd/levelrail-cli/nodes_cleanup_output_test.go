package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintNodeCleanupCandidatesVersusRemovable(t *testing.T) {
	kept := func(name, why string) apiclient.NodeCleanupItem {
		return apiclient.NodeCleanupItem{Name: name, Action: "kept", Detail: why}
	}
	tests := []struct {
		name  string
		items []apiclient.NodeCleanupItem
		want  []string
		deny  []string
	}{
		{"two candidates none removable", []apiclient.NodeCleanupItem{kept("a", "matches keep_images"), kept("b", "")},
			[]string{"2 candidates, 0 removable", "matches keep_images", "kept by the safety rules", "all 2 candidate(s) were skipped"},
			[]string{"no safe candidates"}},
		{"no candidates", nil, []string{"0 candidates, 0 removable", "no safe candidates"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var r apiclient.NodeCleanupResult
			r.Preview.Classes = []apiclient.NodeCleanupClass{{Name: "dangling_images", Deletable: true, Items: tc.items}}
			var buf bytes.Buffer
			printNodeCleanup(&buf, r)
			out := buf.String()
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output missing %q:\n%s", w, out)
				}
			}
			for _, d := range tc.deny {
				if strings.Contains(out, d) {
					t.Errorf("output has %q:\n%s", d, out)
				}
			}
		})
	}
}
