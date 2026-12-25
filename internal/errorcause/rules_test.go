package errorcause

import (
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	issue := func(app, title string, m int) Issue {
		return Issue{App: app, Fingerprint: app + "-" + title, Title: title, FirstSeen: at(m)}
	}
	db := Dependency{Kind: DependencyDatabase, Name: "orders-db", Hosts: []string{"db-orders-db", "orders-db.mesh.internal"}}
	tests := []struct {
		name string
		in   Input
		want []string
	}{
		{"database outage", Input{Dependencies: []Dependency{db}, Issues: []Issue{
			issue("web", "dial tcp db-orders-db:5432: connect: connection refused", 2),
			issue("worker", "ECONNREFUSED orders-db", 3),
			issue("api", "could not reach orders-db.mesh.internal:5432", 6),
		}}, []string{"shared_dependency orders-db 3"}},
		{"same database, hours apart", Input{Dependencies: []Dependency{db}, Issues: []Issue{
			issue("web", "orders-db timeout", 0), issue("worker", "orders-db timeout", 120),
		}}, nil},
		{"one bad deploy", Input{Deploys: []Deploy{{App: "web", ID: "d2", Live: at(1)}}, Issues: []Issue{
			issue("web", "TypeError", 2), issue("web", "RangeError", 4), issue("worker", "KeyError", 3),
			issue("web", "old build error during the next build", 0),
		}}, []string{"deploy web 2"}},
		{"unrelated errors in one minute", Input{Dependencies: []Dependency{db, {Kind: DependencyApp, Name: "api"}}, Issues: []Issue{
			issue("web", "api returned a bad shape", 1), issue("worker", "api key missing", 1),
		}}, nil},
		{"domains and files are not apps", Input{Dependencies: []Dependency{{Kind: DependencyApp, Name: "api"}, {Kind: DependencyApp, Name: "server"}}, Issues: []Issue{
			issue("web", "GET https://api.stripe.com failed", 1), issue("worker", "timeout at https://api.stripe.com", 1),
			issue("web", "boom at server.js:10", 1), issue("worker", "server.js:22 TypeError", 1),
		}}, nil},
		{"an app by its host", Input{Dependencies: []Dependency{{Kind: DependencyApp, Name: "api", Hosts: []string{"api.mesh.internal"}}}, Issues: []Issue{
			issue("web", "dial api:3000 refused", 1), issue("worker", "GET http://api.mesh.internal/x failed", 2),
		}}, []string{"shared_dependency api 2"}},
		{"same error in one repository", Input{Repos: map[string]string{"web": "r", "admin": "r", "other": "x"}, Issues: []Issue{
			issue("web", "user 12 not found", 0), issue("admin", "user 90 not found", 500), issue("other", "user 3 not found", 1),
		}}, []string{"repository  2"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Window, tc.in.DeployWindow = 10*time.Minute, 30*time.Minute
			var got []string
			for _, c := range Find(tc.in) {
				got = append(got, c.Kind+" "+c.Subject+" "+strconv.Itoa(len(c.Members)))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("causes = %q, want %q", got, tc.want)
			}
		})
	}
}
