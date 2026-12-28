package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintFoldedAppsTable(t *testing.T) {
	apps := []appResource{
		{Name: "shop", Image: "a:1"},
		{Name: "shop-pr-7", Image: "a:2", PreviewOf: &apiclient.AppPreviewOf{App: "shop", PRNumber: 7}},
	}
	var folded bytes.Buffer
	printFoldedAppsTable(&folded, apps, false)
	if strings.Contains(folded.String(), "shop-pr-7") || !strings.Contains(folded.String(), "previews hidden: 1") {
		t.Errorf("folded table = %q", folded.String())
	}
	var all bytes.Buffer
	printFoldedAppsTable(&all, apps, true)
	if !strings.Contains(all.String(), "shop-pr-7") || strings.Contains(all.String(), "previews hidden") {
		t.Errorf("--previews table = %q", all.String())
	}
	var only bytes.Buffer
	printFoldedAppsTable(&only, apps[1:], false)
	if only.String() != "previews hidden: 1 (--previews shows them)\n" {
		t.Errorf("only previews = %q", only.String())
	}
}
