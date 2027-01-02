package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/appexport"
)

func TestBundleEnvMultilineBackslashValueRoundTrips(t *testing.T) {
	want := "a\\b\nK=v"
	files, err := appexport.Render(appexport.Input{AppName: "a", Services: []appexport.Service{{Key: "web", Image: "nginx", Env: map[string]string{"SCRIPT": want}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name != bundleEnvName {
			continue
		}
		plain, _, err := parseBundleEnv(f.Content)
		if err != nil || len(plain) != 1 {
			t.Fatalf("plain = %q, %v", plain, err)
		}
		for _, v := range plain {
			if v != want {
				t.Fatalf("value = %q, want %q", v, want)
			}
		}
		return
	}
	t.Fatal("no env file")
}
