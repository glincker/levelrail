package brand

import "testing"

func TestOverridesNormalizeAndWith(t *testing.T) {
	t.Parallel()
	base := &Brand{Name: "Base", PrimaryColor: "#111111", DocsURL: "https://docs.example"}
	o, err := Overrides{Name: "  New  ", PrimaryColor: "#abcdef"}.Normalize()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	got := base.With(o)
	if got.Name != "New" || got.PrimaryColor != "#abcdef" || got.DocsURL != "https://docs.example" {
		t.Fatalf("with = %+v, want edits over base and base docs kept", got)
	}
	if base.Name != "Base" {
		t.Fatal("With must not mutate the receiver")
	}
	for _, bad := range []Overrides{
		{PrimaryColor: "blue"}, {SupportURL: "ftp://x"}, {SupportEmail: "a b"}, {Name: "a\nb"}, {LogoSVG: "<svg onload=x()/>"},
	} {
		if _, err := bad.Normalize(); err == nil {
			t.Errorf("Normalize(%+v) accepted, want error", bad)
		}
	}
}
