package alerting

import "testing"

func TestEventTitle(t *testing.T) {
	cases := []struct {
		name, subject, want string
	}{
		{"High CPU", "", "High CPU"},
		{"App unhealthy", "web", "App unhealthy: web"},
		{"web is down", "web", "web is down"},
	}
	for _, c := range cases {
		got := Event{Rule: Rule{Name: c.name, Subject: c.subject}}.title()
		if got != c.want {
			t.Errorf("title(%q, %q) = %q, want %q", c.name, c.subject, got, c.want)
		}
	}
}
