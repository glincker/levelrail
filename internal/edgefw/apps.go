package edgefw

import (
	"maps"
	"slices"
	"strings"
)

// AppScopePrefix marks a rule scope that names an app instead of a host.
const AppScopePrefix = "app:"

const maxAppName = 128

// AppScope splits an "app:NAME" scope.
func AppScope(scope string) (string, bool) {
	name, ok := strings.CutPrefix(scope, AppScopePrefix)
	return name, ok && name != ""
}

func validScope(s string) bool {
	if name, ok := strings.CutPrefix(s, AppScopePrefix); ok {
		return name != "" && len(name) <= maxAppName && validAppName(name)
	}
	return validHost(s)
}

func validAppName(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

// appHosts resolves a host to the app that serves it; keys may be wildcards.
type appHosts map[string]string

func (a appHosts) appFor(host string) string {
	if app, ok := a[host]; ok {
		return app
	}
	if i := strings.IndexByte(host, '.'); i > 0 {
		return a["*"+host[i:]]
	}
	return ""
}

// SetAppHosts installs the saved domains of each app (a host may start with
// "*."), so rules scoped to an app follow them.
func (e *Engine) SetAppHosts(byApp map[string][]string) {
	saved := appHosts{}
	for _, app := range slices.Sorted(maps.Keys(byApp)) {
		for _, h := range byApp[app] {
			saved[strings.ToLower(h)] = strings.ToLower(app)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.savedHosts = saved
	e.mergeHosts()
}

// SetRoutedHosts installs which app the ingress serves each host for. It adds
// the hosts no one saved, such as automatic hostnames, and wins over a saved one.
func (e *Engine) SetRoutedHosts(owners map[string]string) {
	routed := make(appHosts, len(owners))
	for h, app := range owners {
		routed[strings.ToLower(h)] = strings.ToLower(app)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.routedHosts = routed
	e.mergeHosts()
}

// mergeHosts installs saved and routed hosts together; the caller holds mu.
func (e *Engine) mergeHosts() {
	next := make(appHosts, len(e.savedHosts)+len(e.routedHosts))
	maps.Copy(next, e.savedHosts)
	maps.Copy(next, e.routedHosts)
	if maps.Equal(*e.apps.Load(), next) {
		return
	}
	e.apps.Store(&next)
	e.install(e.rules)
}

func (c *compiledRule) inScope(host string, apps *appHosts) bool {
	if c.scope == "" || c.scope == host {
		return true
	}
	app, ok := AppScope(c.scope)
	return ok && apps.appFor(host) == app
}

// HasApp reports whether any host is served by app.
func (e *Engine) HasApp(app string) bool {
	for _, name := range *e.apps.Load() {
		if name == app {
			return true
		}
	}
	return false
}
