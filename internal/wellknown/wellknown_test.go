package wellknown

import (
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

func TestValidate(t *testing.T) {
	const good = "Contact: mailto:sec@example.com\nExpires: 2027-06-01T00:00:00Z\n"
	tests := []struct {
		name, kind, content, wantErr string
	}{
		{"security ok", KindSecurityTxt, "# hi\n" + good, ""},
		{"security no contact", KindSecurityTxt, "Expires: 2027-06-01T00:00:00Z\n", "Contact"},
		{"security no expires", KindSecurityTxt, "Contact: mailto:a@b.co\n", "exactly one Expires"},
		{"security two expires", KindSecurityTxt, good + "Expires: 2027-07-01T00:00:00Z\n", "exactly one Expires"},
		{"security expired", KindSecurityTxt, "Contact: mailto:a@b.co\nExpires: 2026-01-01T00:00:00Z\n", "past"},
		{"security plain email", KindSecurityTxt, "Contact: a@b.co\n", "mailto"},
		{"security http contact", KindSecurityTxt, "Contact: http://example.com\n", "https"},
		{"security not a field", KindSecurityTxt, "hello\n", "Field: value"},
		{"apple ok", KindAppleApp, `{"applinks":{"details":[]}}`, ""},
		{"apple empty", KindAppleApp, `{"other":1}`, "applinks"},
		{"apple not json", KindAppleApp, `nope`, "JSON object"},
		{"assetlinks ok", KindAssetLinks, `[{"relation":["x"],"target":{"namespace":"android_app"}}]`, ""},
		{"assetlinks object", KindAssetLinks, `{}`, "JSON array"},
		{"assetlinks no target", KindAssetLinks, `[{"relation":["x"]}]`, "relation and target"},
		{"unknown kind", "robots.txt", "x", "unknown file"},
		{"empty", KindSecurityTxt, "  ", "required"},
		{"control", KindSecurityTxt, good + "\x00", "control"},
		{"too big", KindSecurityTxt, good + "# " + strings.Repeat("a", 2000), "limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.kind, tt.content, 1024, testNow)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestRenderSecurityTxt_ValidatesAndCannotInjectLines(t *testing.T) {
	out := RenderSecurityTxt(SecurityTxt{
		Contacts: []string{"sec@example.com"},
		Expires:  testNow.AddDate(0, 6, 0),
		Policy:   "https://example.com/p\nContact: mailto:evil@example.com",
	})
	if err := Validate(KindSecurityTxt, out, 1024, testNow); err != nil {
		t.Fatalf("rendered file invalid: %v\n%s", err, out)
	}
	if strings.Contains(out, "\nContact: mailto:evil") {
		t.Fatalf("a value added its own line:\n%s", out)
	}
	if at, ok := SecurityExpiry(out); !ok || !at.Equal(testNow.AddDate(0, 6, 0)) {
		t.Fatalf("SecurityExpiry() = %v, %v", at, ok)
	}
}
