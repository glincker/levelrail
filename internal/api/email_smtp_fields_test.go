package api

import "testing"

func TestEmailSettingsSMTPHostAndPort(t *testing.T) {
	for name, req := range map[string]emailSettingsResource{
		"url host":  {SMTPHost: "smtp://mail.example.com"},
		"host port": {SMTPHost: "mail.example.com:587"},
		"big port":  {SMTPPort: 70000},
	} {
		if err := validateEmailSettingsRequest(req); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if msg := bareHostProblem("host", "2001:db8::1"); msg != "" {
		t.Errorf("IPv6 refused: %s", msg)
	}
}
