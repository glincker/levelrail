package spec

import (
	"net/url"
	"strings"
	"testing"
)

func TestHostnameFromInput(t *testing.T) {
	for in, want := range map[string]string{
		"https://App.Example.com/path?q=1":                                "app.example.com",
		url.UserPassword("user", "pw").String() + "@app.example.com:8443": "app.example.com",
		" app.example.com. ":                                              "app.example.com",
		"*.example.com":                                                   "*.example.com",
	} {
		if got := HostnameFromInput(in); got != want {
			t.Errorf("HostnameFromInput(%q) = %q, want %q", in, got, want)
		}
	}
	_, err := ValidateAppDomain("https://app.example.com/x")
	if err == nil || !strings.Contains(err.Error(), `use the hostname "app.example.com"`) {
		t.Errorf("ValidateAppDomain error = %v, want the hostname named", err)
	}
}
