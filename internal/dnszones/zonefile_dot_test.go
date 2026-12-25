package dnszones

import (
	"strings"
	"testing"
)

func TestExportBIND_NoDoubleDot(t *testing.T) {
	out := ExportBIND("example.com", []RecordSet{{Name: "www", Type: "CNAME", TTL: 300, Values: []string{"host.example.net."}}})
	if strings.Contains(out, "..") {
		t.Fatalf("export = %q", out)
	}
}
