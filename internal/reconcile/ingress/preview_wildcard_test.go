package ingress

import (
	"context"
	"strings"
	"testing"
)

func TestPreviewDomainWildcardForReasons(t *testing.T) {
	tests := []struct {
		name       string
		state      PreviewWildcardState
		hasDNS     bool
		wantDomain string
		wantNote   string
	}{
		{"off", PreviewWildcardState{}, true, "", ""},
		{"confirmed with provider", PreviewWildcardState{Domain: "p.example.com", Confirmed: true}, true, "p.example.com", ""},
		{"record not confirmed", PreviewWildcardState{Domain: "p.example.com"}, true, "", "not confirmed"},
		{"credential missing", PreviewWildcardState{Domain: "p.example.com", Confirmed: true}, false, "", "DNS provider credential missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Controller{previewWildcard: func(context.Context) PreviewWildcardState { return tt.state }}
			got := c.previewWildcardFor(context.Background(), func(string) string {
				if tt.hasDNS {
					return ""
				}
				return "DNS provider credential missing"
			})
			if got.Domain != tt.wantDomain {
				t.Fatalf("domain = %q, want %q", got.Domain, tt.wantDomain)
			}
			snap := c.issues.snapshot()
			if tt.wantNote == "" {
				if len(snap) != 0 {
					t.Fatalf("unexpected issues: %+v", snap)
				}
				return
			}
			if len(snap) != 1 || snap[0].Domain != "*."+tt.state.Domain || !strings.Contains(snap[0].Message, tt.wantNote) {
				t.Fatalf("issues = %+v, want one containing %q", snap, tt.wantNote)
			}
		})
	}
	if got := (&Controller{}).previewWildcardFor(context.Background(), func(string) string { return "" }); got.Domain != "" {
		t.Fatal("nil reader must be off")
	}
}
