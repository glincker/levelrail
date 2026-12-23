package api

import (
	"net/http"
	"strings"
	"testing"
)

const meViewModePath = "/api/v1/me/preferences/view-mode"

func TestMeViewMode_PerSurfaceRoundTrip(t *testing.T) {
	h := newCodeHarness(t, false)
	own := h.userSession()
	other := accountOtherUser(t, h)

	if rec := h.send(http.MethodGet, meViewModePath, "", "", own); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{}` {
		t.Fatalf("unset get = %d %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{"surface":"project","mode":"canvas"}`, `{"surface":"infra","mode":"dashboard"}`} {
		if rec := h.send(http.MethodPut, meViewModePath, body, "", own); rec.Code != http.StatusOK {
			t.Fatalf("put %s = %d %s", body, rec.Code, rec.Body.String())
		}
	}
	rec := h.send(http.MethodGet, meViewModePath, "", "", own)
	if !strings.Contains(rec.Body.String(), `"project":"canvas"`) || !strings.Contains(rec.Body.String(), `"infra":"dashboard"`) {
		t.Fatalf("own get = %s", rec.Body.String())
	}
	if rec = h.send(http.MethodGet, meViewModePath, "", "", other); strings.TrimSpace(rec.Body.String()) != `{}` {
		t.Fatalf("other user sees %s", rec.Body.String())
	}
	if rec = h.send(http.MethodDelete, meViewModePath, "", "", own); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec = h.send(http.MethodGet, meViewModePath, "", "", own); strings.TrimSpace(rec.Body.String()) != `{}` {
		t.Fatalf("after reset = %s", rec.Body.String())
	}
}

func TestMeViewMode_ShellSurface(t *testing.T) {
	h := newCodeHarness(t, false)
	own := h.userSession()
	if rec := h.send(http.MethodPut, meViewModePath, `{"surface":"shell","mode":"canvas"}`, "", own); rec.Code != http.StatusOK {
		t.Fatalf("put shell canvas = %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.send(http.MethodPut, meViewModePath, `{"surface":"shell","mode":"dashboard"}`, "", own); rec.Code != http.StatusBadRequest {
		t.Fatalf("shell dashboard = %d, want 400", rec.Code)
	}
	if rec := h.send(http.MethodGet, meViewModePath, "", "", own); !strings.Contains(rec.Body.String(), `"shell":"canvas"`) {
		t.Fatalf("get = %s", rec.Body.String())
	}
}

func TestMeViewMode_RejectsUnknownValues(t *testing.T) {
	h := newCodeHarness(t, false)
	own := h.userSession()
	for name, body := range map[string]string{
		"surface": `{"surface":"apps","mode":"canvas"}`,
		"mode":    `{"surface":"project","mode":"grid"}`,
		"empty":   `{}`,
	} {
		if rec := h.send(http.MethodPut, meViewModePath, body, "", own); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
}
