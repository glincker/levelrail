package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spendcap"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

func TestLimitErrorsStateTheNumber(t *testing.T) {
	status, statusDB, statusCookie := newStatusRouter(t, 100)
	status.SetIncidents(statusDB, 16)
	seedInternalIncident(t, statusDB, "limitinc")
	viewer, viewerDB, _ := newViewerTestRouter(t, store.EnginePostgres)
	viewerCookie := loginTestSession(t, viewer, viewerDB)
	sqlMax := viewer.databaseViewerLimits(t.Context()).SQLBytes
	groupMax := statuspage.TuningFromEnv().GroupNameMax

	cases := []struct {
		name   string
		rt     *Router
		cookie *http.Cookie
		path   string
		body   string
		limit  int
	}{
		{"incident note", status, statusCookie, "/api/v1/incidents/limitinc/notes", `{"body":"` + strings.Repeat("a", 17) + `"}`, 16},
		{"spend cap reason", status, statusCookie, "/api/v1/apps/web/budget/resume", `{"reason":""}`, spendcap.MaxReasonLen},
		{"status group name", status, statusCookie, "/api/v1/status-page/groups", `{"name":""}`, groupMax},
		{"saved query sql", viewer, viewerCookie, "/api/v1/databases/main/saved-queries", `{"name":"q","sql":""}`, sqlMax},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := apiDo(t, tc.rt, tc.cookie, http.MethodPost, tc.path, tc.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), strconv.Itoa(tc.limit)) {
				t.Errorf("got %d %s, want 400 naming %d", rec.Code, rec.Body.String(), tc.limit)
			}
		})
	}
}
