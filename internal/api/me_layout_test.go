package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestCanonicalLayout(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		ok       bool
	}{
		{"empty doc", `{"v":1}`, true},
		{"deltas", `{"v":1,"nav":{"groups":{},"items":{"hidden":["mail"]}},"cards":{"order":["apps"]}}`, true},
		{"no version", `{}`, false},
		{"unknown field", `{"v":1,"theme":"x"}`, false},
		{"not an object", `[1]`, false},
	} {
		if _, err := canonicalLayout([]byte(tc.in)); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
}

func TestMeLayout_OwnOnlyAndSizeCap(t *testing.T) {
	const path = "/api/v1/me/preferences/layout"
	h := newCodeHarness(t, false)
	own := h.userSession()
	other := accountOtherUser(t, h)

	body := `{"v":1,"nav":{"groups":{},"items":{"hidden":["mail"]}}}`
	if rec := h.send(http.MethodPut, path, body, "", own); rec.Code != http.StatusOK {
		t.Fatalf("put = %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.send(http.MethodGet, path, "", "", other); strings.TrimSpace(rec.Body.String()) != `{"layout":null}` {
		t.Fatalf("other user sees %s", rec.Body.String())
	}
	h.send(http.MethodDelete, path, "", "", other)
	if rec := h.send(http.MethodGet, path, "", "", own); !strings.Contains(rec.Body.String(), `"mail"`) {
		t.Fatalf("own layout = %s", rec.Body.String())
	}
	big := `{"v":1,"navPins":["` + strings.Repeat("a", preferenceDefaultMaxBytes) + `"]}`
	if rec := h.send(http.MethodPut, path, big, "", own); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize = %d", rec.Code)
	}
}
