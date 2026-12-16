package platformimport

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/compose"
)

// composeDatabaseRepos are matched exactly, so a tool named after an engine stays an app.
var composeDatabaseRepos = map[string]bool{
	"postgres": true, "bitnami/postgresql": true, "pgvector/pgvector": true, "postgis/postgis": true, "timescale/timescaledb": true,
	"mysql": true, "bitnami/mysql": true, "mariadb": true, "bitnami/mariadb": true,
	"redis": true, "bitnami/redis": true, "valkey/valkey": true, "bitnami/valkey": true,
	"mongo": true, "bitnami/mongodb": true,
	"eqalpha/keydb": true, "dragonflydb/dragonfly": true, "clickhouse": true, "clickhouse/clickhouse-server": true,
	"getmeili/meilisearch": true, "qdrant/qdrant": true, "typesense/typesense": true, "memcached": true,
}

func composeEngine(image string) (engine, version string) {
	repo, _, _ := strings.Cut(strings.ToLower(image), "@")
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	if host, rest, ok := strings.Cut(repo, "/"); ok && strings.ContainsAny(host, ".:") {
		repo = rest
	}
	if !composeDatabaseRepos[strings.TrimPrefix(repo, "library/")] {
		return "", ""
	}
	return engineFromImage(image)
}

// composeHealth maps a compose healthcheck onto an exec probe, nil when there is none.
func composeHealth(h *compose.Healthcheck) *HealthCheck {
	// ref: 1116bdf5c3ec
	if h == nil || h.Disable || len(h.Test) == 0 {
		return nil
	}
	var argv []string
	switch h.Test[0] {
	case "NONE":
		return nil
	case "CMD":
		argv = append(argv, h.Test[1:]...)
	case "CMD-SHELL":
		argv = []string{"/bin/sh", "-c", strings.Join(h.Test[1:], " ")}
	default:
		argv = []string{"/bin/sh", "-c", strings.Join(h.Test, " ")}
	}
	if len(argv) == 0 {
		return nil
	}
	seconds := func(s string) int {
		d, err := time.ParseDuration(s)
		if err != nil {
			return 0
		}
		return int(d / time.Second)
	}
	return &HealthCheck{Exec: argv, IntervalSeconds: seconds(h.Interval), TimeoutSeconds: seconds(h.Timeout), Retries: h.Retries}
}

// composeEnv marks secrets by key or by a password inside a URL value. An unexpanded
// reference in a secret is dropped so it is never stored as the secret itself.
func composeEnv(key, value string) (Env, *Note) {
	secret := LooksSecret(key)
	if u, err := url.Parse(value); err == nil && u.User != nil {
		if _, has := u.User.Password(); has {
			secret = true
		}
	}
	if !strings.Contains(value, "${") {
		return Env{Key: key, Value: value, Secret: secret}, nil
	}
	if secret {
		return Env{Key: key, Secret: true}, nil
	}
	return Env{Key: key, Value: value}, &Note{
		Reason: "env " + key + " holds a variable reference that is not expanded", Manual: "set the real value of " + key}
}

// composeNotes explains everything on one service that the import does not carry over.
func composeNotes(name string, s compose.Service, unsupported []compose.ImportUnsupported) []Note {
	var out []Note
	if len(s.DependsOn) > 0 {
		out = append(out, Note{Reason: "depends_on (" + strings.Join(s.DependsOn, ", ") + ") is not carried over as a start order",
			Manual: "start those services first, or deploy the file as one compose app to keep the order"})
	}
	if s.Restart == "no" || strings.HasPrefix(s.Restart, "on-failure") {
		out = append(out, Note{Reason: "restart policy " + s.Restart + " is not carried over, apps are always restarted"})
	}
	if len(s.Command) > 0 || len(s.Entrypoint) > 0 {
		out = append(out, Note{Reason: "command and entrypoint overrides are not carried over",
			Manual: "set the start command in the app settings"})
	}
	for _, u := range unsupported {
		// Same-file extends is already merged by the parser, and build-only services are listed separately.
		if u.Service != name || u.Feature == "extends" || u.Feature == "build" {
			continue
		}
		out = append(out, Note{Reason: u.Feature + ": " + u.Reason, Manual: u.Alternative})
	}
	return out
}

// databaseEnvNotes names the env keys that point at a database service, never their values.
func databaseEnvNotes(app *App, databases []Database) {
	for _, db := range databases {
		host := regexp.MustCompile(`(^|@|//)` + regexp.QuoteMeta(db.Name) + `($|[:/?])`)
		var keys []string
		for _, e := range app.Env {
			if host.MatchString(e.Value) {
				keys = append(keys, e.Key)
			}
		}
		if len(keys) == 0 {
			continue
		}
		sort.Strings(keys)
		app.Notes = append(app.Notes, Note{
			Reason: strings.Join(keys, ", ") + " points at the " + db.Name + " service, which has to be a managed database here",
			Manual: "connect it with: databases link " + SanitizeName(db.Name) + " " + SanitizeName(app.Name)})
	}
}
