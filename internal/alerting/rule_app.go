package alerting

import (
	"strings"

	"github.com/glincker/levelrail/internal/dbauthz"
)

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

// subjectResource is the resource routes and push audiences follow: a database rule belongs to its owner app.
func (r Rule) subjectResource() string {
	if r.OwnerApp != "" && strings.HasPrefix(r.ResourceID, dbauthz.ResourcePrefix) {
		return "service:" + r.OwnerApp
	}
	return r.ResourceID
}

// target is the resource a notification, its logs and its changes are about.
func (r Rule) target() string {
	if r.Subject != "" {
		return "service:" + r.Subject
	}
	return r.ResourceID
}

// scopedApp is the one app a rule is limited to, "" when it watches them all.
func (r Rule) scopedApp() string {
	app, ok := strings.CutPrefix(r.ResourceID, "service:")
	if !ok {
		return ""
	}
	return app
}
