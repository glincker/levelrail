package apiclient

import "testing"

func TestWebURLs(t *testing.T) {
	tests := []struct{ got, want string }{
		{AppWebURL("https://panel.example.com/", "web"), "https://panel.example.com/apps/web"},
		{AppWebURL("https://panel.example.com", "a b/c?d"), "https://panel.example.com/apps/a%20b%2Fc%3Fd"},
		{DeployWebURL("https://panel.example.com/", "dep_1"), "https://panel.example.com/deployments?d=dep_1"},
		{DeployWebURL("https://panel.example.com", "a&b#c"), "https://panel.example.com/deployments?d=a%26b%23c"},
		{AppWebURL("", "web"), ""},
		{AppWebURL("https://panel.example.com", ""), ""},
		{DeployWebURL("https://panel.example.com", ""), ""},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("WebURL = %q, want %q", tc.got, tc.want)
		}
	}
}
