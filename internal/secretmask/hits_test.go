package secretmask

import (
	"slices"
	"strings"
	"testing"
)

func TestMaskHitsReportsSlotsNotValues(t *testing.T) {
	r := New()
	const fake = "fake-secret-value/0001"
	r.AddNamed("web", "API_KEY", fake)
	r.Add("fake-unlabelled-value")
	for _, line := range []string{"key=" + fake, "q=fake-secret-value%2F0001"} {
		out, ids := r.MaskHits(line)
		if out != r.Mask(line) {
			t.Fatalf("MaskHits output differs from Mask")
		}
		if len(ids) != 1 || !slices.Equal(r.Origins(ids[0]), []Origin{{"web", "API_KEY"}}) {
			t.Fatalf("ids = %v", ids)
		}
	}
	if _, ids := r.MaskHits("x fake-unlabelled-value"); len(ids) != 0 {
		t.Fatalf("unlabelled value reported: %v", ids)
	}
	r.Label("web", "OTHER", "never-registered-value")
	if r.Len() != 2 {
		t.Fatalf("Label registered a value")
	}
}

func TestDetectShapes(t *testing.T) {
	f := func(n int) string { return strings.Repeat("F", n) }
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"id=AKIA" + f(16), []string{ShapeAWSAccessKey}},
		{"id=AKIA" + f(15), nil},
		{"xAKIA" + f(16), nil},
		{"token ghp_" + f(36) + " sk_live_" + f(24), []string{ShapeGitHubToken, ShapeStripeLiveKey}},
		{"-----BEGIN RSA PRIVATE KEY-----", []string{ShapePrivateKey}},
		{"-----BEGIN CERTIFICATE-----", nil},
		{"nothing to see here", nil},
	} {
		if got := DetectShapes(tc.line, 4096); !slices.Equal(got, tc.want) {
			t.Errorf("DetectShapes(case %d chars) = %v, want %v", len(tc.line), got, tc.want)
		}
	}
	if got := DetectShapes(strings.Repeat(" ", 100)+"AKIA"+f(16), 50); got != nil {
		t.Errorf("scan limit ignored: %v", got)
	}
}

func BenchmarkDetectShapes(b *testing.B) {
	line := strings.Repeat("GET /api/v1/things 200 12ms ", 40)
	for b.Loop() {
		DetectShapes(line, 16384)
	}
}
