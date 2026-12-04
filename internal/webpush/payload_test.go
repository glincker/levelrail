package webpush

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestEncodePayloadLink(t *testing.T) {
	cases := map[string]string{
		"/apps/web/alerts":             "/apps/web/alerts",
		"":                             "",
		"https://evil.example/x":       "",
		"//evil.example/x":             "",
		"javascript:alert(1)":          "",
		"/\\evil.example":              "",
		"/\t/evil.example":             "",
		"/" + strings.Repeat("a", 600): "",
	}
	for in, want := range cases {
		raw, err := encodePayload("t", strings.Repeat("b", 8000), alerting.PushLink{URL: in, Tag: "alert-1"})
		if err != nil {
			t.Fatalf("encodePayload(%q) error = %v", in, err)
		}
		var got pushPayload
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if got.URL != want || got.Tag != "alert-1" || len(raw) > maxPayloadBytes {
			t.Errorf("encodePayload(%q) url = %q tag = %q size = %d", in, got.URL, got.Tag, len(raw))
		}
	}
}
