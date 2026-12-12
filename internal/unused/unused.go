// Package unused finds apps, secrets and routes nobody uses. It only reports;
// callers decide what to clean up.
package unused

import (
	"sort"
	"strings"
	"time"
)

const day = 24 * time.Hour

// App is the slice of an app the report needs.
type App struct {
	Name       string
	Stopped    bool
	LastActive time.Time
	Domains    []string
	// SecretConns names the secret connections the app env refers to.
	SecretConns []string
}

// IdleApp is a stopped app past the threshold.
type IdleApp struct {
	Name     string    `json:"name"`
	IdleDays int       `json:"idle_days"`
	Since    time.Time `json:"since"`
}

// Secret names a secret that nothing refers to. Names only, never a value.
type Secret struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Owner  string `json:"owner,omitempty"`
	Reason string `json:"reason"`
}

// Route is a domain whose app is stopped or gone.
type Route struct {
	Domain string `json:"domain"`
	App    string `json:"app,omitempty"`
	Reason string `json:"reason"`
}

// Reasons and kinds shown to the caller.
const (
	ReasonAppStopped   = "app_stopped"
	ReasonAppDeleted   = "app_deleted"
	ReasonNoReference  = "no_reference"
	KindConnection     = "connection"
	KindOrphanedSecret = "orphaned_app_secret" //nolint:gosec // kind label, not a credential
)

// IdleApps lists stopped apps whose last activity is at least days old, oldest first.
// days <= 0 turns the report off.
func IdleApps(apps []App, days int, now time.Time) []IdleApp {
	// ref: 871cd0f6aaef
	out := []IdleApp{}
	if days <= 0 {
		return out
	}
	cutoff := now.Add(-time.Duration(days) * day)
	for _, a := range apps {
		if !a.Stopped || a.LastActive.IsZero() || a.LastActive.After(cutoff) {
			continue
		}
		out = append(out, IdleApp{Name: a.Name, IdleDays: int(now.Sub(a.LastActive) / day), Since: a.LastActive})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Since.Equal(out[j].Since) {
			return out[i].Since.Before(out[j].Since)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// OwnedSecret is a stored app secret by owner and key.
type OwnedSecret struct{ Owner, Key string }

// FindSecrets returns connections no app refers to and app secrets whose app
// no longer exists. connections and secrets may be empty; apps is every app.
func FindSecrets(connections []string, secrets []OwnedSecret, apps []App) []Secret {
	out := []Secret{}
	used := map[string]bool{}
	live := map[string]bool{}
	for _, a := range apps {
		live[a.Name] = true
		for _, c := range a.SecretConns {
			used[c] = true
		}
	}
	for _, c := range connections {
		if !used[c] {
			out = append(out, Secret{Kind: KindConnection, Name: c, Reason: ReasonNoReference})
		}
	}
	for _, s := range secrets {
		if !live[s.Owner] {
			out = append(out, Secret{Kind: KindOrphanedSecret, Name: s.Key, Owner: s.Owner, Reason: ReasonAppDeleted})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Owner != b.Owner {
			return a.Owner < b.Owner
		}
		return a.Name < b.Name
	})
	return out
}

// DeadRoutes lists domains served by a stopped app, plus redirect domains that
// no app serves any more.
func DeadRoutes(apps []App, redirectDomains []string) []Route {
	out := []Route{}
	served := map[string]bool{}
	for _, a := range apps {
		for _, d := range a.Domains {
			served[strings.ToLower(d)] = true
			if a.Stopped {
				out = append(out, Route{Domain: d, App: a.Name, Reason: ReasonAppStopped})
			}
		}
	}
	for _, d := range redirectDomains {
		if !served[strings.ToLower(d)] {
			out = append(out, Route{Domain: d, Reason: ReasonAppDeleted})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		return out[i].App < out[j].App
	})
	return out
}

// ConnFromEnv returns the connection named by a secret://conn/path#key value.
func ConnFromEnv(v string) string {
	rest, ok := strings.CutPrefix(v, "secret://")
	if !ok {
		return ""
	}
	conn, _, _ := strings.Cut(rest, "/")
	return conn
}
