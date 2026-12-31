package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintComposePreview_ShowsNotices(t *testing.T) {
	var out bytes.Buffer
	var res apiclient.ComposePreview
	if err := json.Unmarshal([]byte(`{"notices":[{"level":"warning","message":"network note"}]}`), &res); err != nil {
		t.Fatal(err)
	}
	printComposePreview(&out, res)
	if !strings.Contains(out.String(), "warning: network note") {
		t.Errorf("output %q omits the notice", out.String())
	}
}
