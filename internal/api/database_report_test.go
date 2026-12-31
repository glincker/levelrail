package api

import (
	"strings"
	"testing"
)

func TestReportMarkdownSaysUnavailable(t *testing.T) {
	got := reportMarkdown(databaseReportResponse{Database: "shop", Engine: "postgres"})
	if n := strings.Count(got, "\nunavailable\n"); n != 5 {
		t.Errorf("unavailable sections = %d, want 5:\n%s", n, got)
	}
}
