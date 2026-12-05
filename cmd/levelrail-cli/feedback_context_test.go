package main

import (
	"context"
	"strings"
	"testing"
)

func TestFeedbackCarriesTemplateAndDoctorSummary(t *testing.T) {
	stubFeedback(t, "", false)
	old := feedbackDoctor
	t.Cleanup(func() { feedbackDoctor = old })
	feedbackDoctor = func(context.Context, func(string) (string, bool)) systemDoctorResource {
		return systemDoctorResource{Checks: []doctorCheckResource{{Code: "docker", Status: "fail", Name: "secret-host.internal /home/me"}}}
	}
	out, errOut, code := runFeedbackForTest(t, map[string]string{"CI": "1"}, "bug", "--template", "ghost")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	body := feedbackQuery(t, out).Get("context")
	for _, want := range []string{"Template: ghost", "Local doctor: docker fail"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "secret-host") {
		t.Errorf("check detail leaked:\n%s", body)
	}
	if _, _, code := runFeedbackForTest(t, map[string]string{"CI": "1"}, "bug", "--template", "https://x.test/?token=abc"); code == exitOK {
		t.Error("a malformed template id was accepted")
	}
}
