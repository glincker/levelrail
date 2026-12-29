package diagnose

import "testing"

func TestConfirmedPortMismatchSurvivesTheStoppedContainer(t *testing.T) {
	verdict := "the app listens on port 8080 but the configured port is 3000: change the app port to 8080 and redeploy"
	tests := []struct {
		name string
		port int
		in   Input
		want string
	}{
		{"offers the real port", 3000, Input{Attempt: &AttemptInput{Status: "failed", Error: verdict}}, "8080"},
		{"refused once the port changed", 8080, Input{Attempt: &AttemptInput{Status: "failed", Error: verdict}}, ""},
		{"refused for several ports", 3000, Input{Attempt: &AttemptInput{Status: "failed", Error: "the app listens on port 80, 81 but the configured port is 3000"}}, ""},
		{"not taken from app output", 3000, Input{RecentLogLines: []string{verdict}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.in.Facts.Port = tt.port
			got := ""
			if c := ruleWrongPort(tt.in, tt.in.lines()); c != nil {
				got = c.Fixes[0].Changes[0].To
			}
			if got != tt.want {
				t.Fatalf("fix port = %q, want %q", got, tt.want)
			}
		})
	}
}
