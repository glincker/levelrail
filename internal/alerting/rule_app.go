package alerting

import "strings"

// App names the one app a rule is about, or "" when it reads as a platform alert.
func (r Rule) App() string {
	if IsPlatformKind(r.Kind) || r.ResourceID == DefaultRuleResource {
		return ""
	}
	return strings.TrimPrefix(r.ResourceID, "service:")
}
