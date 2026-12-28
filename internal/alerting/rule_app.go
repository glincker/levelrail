package alerting

import "strings"

// App names the one app a rule is about, or "" when it reads as a platform alert.
func (r Rule) App() string {
	// ref: 933da2abd10b
	if r.Subject != "" {
		return r.Subject
	}
	if IsPlatformKind(r.Kind) || r.ResourceID == DefaultRuleResource || r.ResourceID == LogScopeResource {
		return ""
	}
	return strings.TrimPrefix(r.ResourceID, "service:")
}

// target is the resource a notification, its logs and its changes are about.
func (r Rule) target() string {
	if r.Subject != "" {
		return "service:" + r.Subject
	}
	return r.ResourceID
}
