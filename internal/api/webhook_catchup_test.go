package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestStatusWebhook_MissedEventsWaitForAPersonAndSkipUnpublished(t *testing.T) {
	webhookEnv(t)
	rt, _, cookie := newStatusRouter(t, 100)
	enableStatusPage(t, rt, cookie)
	recv := newStatusHookReceiver(t, http.StatusOK)
	id, _ := createStatusHook(t, rt, cookie, recv.srv.URL, `[]`)
	base := "/api/v1/status-page/webhooks/" + id
	apiDo(t, rt, cookie, http.MethodPost, base+"/pause", "")

	var gone statusIncidentResource
	for _, title := range []string{"kept", "gone"} {
		rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/incidents", `{"kind":"incident","title":"`+title+`"}`)
		if rec.Code != http.StatusCreated {
			t.Fatal(rec.Body.String())
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &gone)
	}

	listed := apiDo(t, rt, cookie, http.MethodGet, base+"/missed", "").Body.String()
	var backlog webhookBacklogResource
	if err := json.Unmarshal([]byte(listed), &backlog); err != nil || len(backlog.Missed) != 2 {
		t.Fatalf("backlog = %s", listed)
	}
	if strings.Contains(listed, recv.srv.URL) {
		t.Errorf("backlog leaks the receiver address: %s", listed)
	}
	body := `{"action":"send","ids":["` + backlog.Missed[0].ID + `","` + backlog.Missed[1].ID + `"]}`
	if rec := apiDo(t, rt, cookie, http.MethodPost, base+"/catch-up", body); rec.Code != http.StatusConflict {
		t.Fatalf("catch up while paused = %d, want 409", rec.Code)
	}

	apiDo(t, rt, cookie, http.MethodPost, base+"/resume", "")
	drainStatusHooks(t, rt, 2)
	if n := len(recv.snapshot()); n != 0 {
		t.Fatalf("resume sent %d events by itself", n)
	}
	if rec := apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/status-page/incidents/"+gone.ID, ""); rec.Code >= http.StatusMultipleChoices {
		t.Fatalf("delete incident = %d", rec.Code)
	}

	for i, want := range []string{`"queued":1`, `"queued":0`} {
		rec := apiDo(t, rt, cookie, http.MethodPost, base+"/catch-up", body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("catch up %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	drainStatusHooks(t, rt, 2)
	calls := recv.snapshot()
	if len(calls) != 1 || !strings.Contains(string(calls[0].body), "kept") {
		t.Fatalf("calls = %d, want only the published incident once", len(calls))
	}
}
