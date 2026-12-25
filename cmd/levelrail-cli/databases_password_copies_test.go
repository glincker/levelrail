package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPasswordCopyChoice(t *testing.T) {
	t.Parallel()
	copies := apiclient.DatabasePasswordCopies{PlanHash: "h", Copies: []apiclient.DatabasePasswordCopy{
		{App: "billing", Key: "DATABASE_URL", Source: "secret", Field: "url"},
		{App: "report", Key: "DSN", Source: "env", Reason: "address"},
	}}
	if _, err := passwordCopyChoice(copies, false, false); err == nil || !strings.Contains(err.Error(), "--link-copies") {
		t.Errorf("no flag: %v", err)
	}
	if _, err := passwordCopyChoice(copies, true, false); err == nil || !strings.Contains(err.Error(), "--leave-copies") {
		t.Errorf("a copy that cannot be linked must stop the rotation: %v", err)
	}
	got, err := passwordCopyChoice(copies, true, true)
	if err != nil || got.PlanHash != "h" || len(got.Link) != 1 || got.Link[0].App != "billing" || len(got.Keep) != 1 || got.Keep[0].App != "report" {
		t.Errorf("both flags = %+v, %v", got, err)
	}
	if _, err := passwordCopyChoice(apiclient.DatabasePasswordCopies{Restricted: true}, true, true); err == nil {
		t.Error("a restricted caller must not go on")
	}
	var out bytes.Buffer
	printPasswordCopies(&out, copies)
	if !strings.Contains(out.String(), "billing  DATABASE_URL: can be linked") {
		t.Errorf("list = %s", out.String())
	}
}
