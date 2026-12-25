package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestWriteSpreadPlan(t *testing.T) {
	var out bytes.Buffer
	writeSpreadPlan(&out, apiclient.SpreadPlan{Rows: []apiclient.SpreadRow{
		{ID: "task:web/a", OldCron: "0 3 * * *", NewCron: "5 3 * * *", Timezone: "UTC", Warnings: []string{"maintenance_window"}},
		{ID: "task:web/b", OldCron: "*/5 * * * *", Reason: "not_plain"},
	}})
	for _, want := range []string{`"0 3 * * *" -> "5 3 * * *"`, "--only", "(not_plain)", "add --yes"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
}

func TestApplySpreadRowsKeepsUndoWhenALaterRowFails(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls > 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(apiclient.SpreadApplyResult{
			Items: []apiclient.SpreadOutcome{{ID: "a", Status: apiclient.SpreadApplied}},
			Undo:  &apiclient.SpreadApplyRequest{PlanHash: "undo-a"},
		})
	}))
	defer srv.Close()
	reqs := spreadOneByOne(apiclient.SpreadPlan{Rows: []apiclient.SpreadRow{
		{ID: "a", NewCron: "5 3 * * *", Selected: true}, {ID: "b", NewCron: "10 3 * * *", Selected: true}, {ID: "c", NewCron: "15 3 * * *"},
	}}, nil)
	if len(reqs) != 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	file := filepath.Join(t.TempDir(), "undo.json")
	res, err := applySpreadRows(context.Background(), apiclient.NewClient(srv.URL, ""), reqs, false, file)
	if err == nil || len(res.items) != 1 {
		t.Fatalf("items = %v, err = %v", res.items, err)
	}
	raw, rerr := os.ReadFile(file) //nolint:gosec // G304: a file in the test temp folder
	if rerr != nil || !strings.Contains(string(raw), "undo-a") {
		t.Fatalf("undo file = %s %v", raw, rerr)
	}
}
