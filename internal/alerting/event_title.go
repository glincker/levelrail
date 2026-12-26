package alerting

import "strings"

// title is the rule name, plus the resource when a shared rule fired for one of them.
func (ev Event) title() string {
	// ref: 79b18d87c889
	name, subject := ev.Rule.Name, ev.Rule.Subject
	if subject == "" || strings.Contains(strings.ToLower(name), strings.ToLower(subject)) {
		return name
	}
	return name + ": " + subject
}
