package e2e

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestDatabaseEngineParams_Live(t *testing.T) {
	cp := startLiveCP(t)
	db := liveCreatePostgres(t, cp, "dbpar")
	base := "/api/v1/databases/" + db

	workMem := func() string {
		code, body := cp.json(t, http.MethodPost, base+"/query", map[string]any{"sql": "SELECT current_setting('work_mem')"})
		var out struct {
			Rows [][]*string `json:"rows"`
		}
		if code != http.StatusOK || json.Unmarshal(body, &out) != nil {
			return ""
		}
		if len(out.Rows) != 1 || len(out.Rows[0]) != 1 || out.Rows[0][0] == nil {
			return ""
		}
		return *out.Rows[0][0]
	}
	if got := workMem(); got != "4MB" {
		t.Fatalf("work_mem before the change = %q, want the 4MB default", got)
	}

	cp.must(t, http.MethodPut, base+"/params", map[string]any{"set": map[string]string{"work_mem": "8MB"}}, nil)
	cp.must(t, http.MethodPost, base+"/params/apply", map[string]any{"confirm": true}, nil)
	liveEventually(t, liveDeployWait, "work_mem 8MB inside the engine", func() (bool, string) {
		got := workMem()
		return got == "8MB", got
	})
}
