package mailtemplates

import (
	"strings"
	"testing"
)

func TestSignInCodeEmailWarnsBesideTheCode(t *testing.T) {
	for _, e := range Events() {
		if e.Key != EventLoginCode {
			continue
		}
		for _, want := range []string{"{{sign_in_code}}\n\nNever read this code to anyone. No one will ask for it.", "{{ip_address}}", "{{browser}}", "{{occurred_at}}"} {
			if !strings.Contains(e.Default.Body, want) {
				t.Errorf("body lacks %q", want)
			}
		}
		return
	}
	t.Fatal("no sign-in code event")
}
