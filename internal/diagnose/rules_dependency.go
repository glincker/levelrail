package diagnose

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ConnectionFieldPrefix marks a manual fix's change as "connect a managed
// database and inject its URL as this env var".
const ConnectionFieldPrefix = "connection."

var dependencyRes = []struct {
	re     *regexp.Regexp
	family string // set when the driver message itself names the database
	dns    bool
}{
	{re: regexp.MustCompile(`connection to server at "([A-Za-z0-9._:-]+)"(?: \([^)]*\))?, port (\d{2,5}) failed: Connection refused`), family: "postgres"},
	{re: regexp.MustCompile(`could not translate host name "([A-Za-z0-9._-]+)"`), family: "postgres", dns: true},
	{re: regexp.MustCompile(`Can't connect to MySQL server on '([A-Za-z0-9._-]+)(?::(\d{2,5}))?'`), family: "mysql"},
	{re: regexp.MustCompile(`Error \d+ connecting to ([A-Za-z0-9._-]+):(\d{2,5})`), family: "redis"},
	{re: regexp.MustCompile(`ECONNREFUSED\s+([A-Za-z0-9._:\[\]-]+):(\d{2,5})\b`)},
	{re: regexp.MustCompile(`dial tcp\s+([A-Za-z0-9._:\[\]-]+):(\d{2,5}): connect: connection refused`)},
	{re: regexp.MustCompile(`getaddrinfo (?:ENOTFOUND|EAI_AGAIN) ([A-Za-z0-9._-]+)`), dns: true},
	{re: regexp.MustCompile(`lookup ([A-Za-z0-9._-]+)(?: on [0-9A-Fa-f.:\[\]]+)?: no such host`), dns: true},
}

var databasePorts = map[int]string{
	3306: "mysql", 5432: "postgres", 6333: "qdrant", 6379: "redis", 6432: "postgres",
	7700: "meilisearch", 8108: "typesense", 8123: "clickhouse", 9200: "opensearch",
	11211: "memcached", 27017: "mongo",
}

var (
	databaseHostRe = regexp.MustCompile(`(?i)(postgres|pgsql|mysql|mariadb|mongo|redis|valkey|clickhouse|meili|opensearch|elastic|memcached|qdrant|typesense|database|(?:^|[-_])(?:db|pg)(?:$|[-_0-9]))`)
	databaseEnvRe  = regexp.MustCompile(`^(?:[A-Z0-9_]*_)?(DATABASE|POSTGRES|POSTGRESQL|MYSQL|MARIADB|REDIS|VALKEY|MONGO|MONGODB|CLICKHOUSE)(?:_DATABASE)?_(?:URL|URI)$`)
)

// The env var name each family's clients conventionally read, DATABASE_URL otherwise.
var databaseEnvNames = map[string]string{
	"redis": "REDIS_URL", "mongo": "MONGODB_URL", "clickhouse": "CLICKHOUSE_URL", "meilisearch": "MEILISEARCH_URL",
	"opensearch": "OPENSEARCH_URL", "memcached": "MEMCACHED_SERVERS", "qdrant": "QDRANT_URL", "typesense": "TYPESENSE_URL",
}

func databaseFamily(token string) string {
	// ref: 40c3542cf8d9
	t := strings.Trim(strings.ToLower(token), "-_0123456789")
	switch t {
	case "postgres", "postgresql", "pgsql", "pg":
		return "postgres"
	case "mysql", "mariadb":
		return "mysql"
	case "mongo", "mongodb":
		return "mongo"
	case "redis", "valkey":
		return "redis"
	case "meili":
		return "meilisearch"
	case "elastic":
		return "opensearch"
	case "db", "database":
		return "database"
	}
	return t
}

type dependencyFailure struct {
	host   string
	port   int
	family string
	dns    bool
}

// parseDependency reads one runtime log line as "a database could not be
// reached". The app's own port is never a dependency.
func parseDependency(in Input, l line) (dependencyFailure, bool) {
	if l.source != "logs" || in.Facts.BuildFailed {
		return dependencyFailure{}, false
	}
	for _, d := range dependencyRes {
		m := d.re.FindStringSubmatch(l.text)
		if m == nil {
			continue
		}
		f := dependencyFailure{host: strings.Trim(m[1], "[]"), family: d.family, dns: d.dns}
		if len(m) > 2 {
			f.port, _ = strconv.Atoi(m[2])
		}
		if f.port != 0 && f.port == in.Facts.Port {
			return dependencyFailure{}, false
		}
		if strings.Contains(strings.ToLower(l.text), "name or service not known") {
			f.dns = true
		}
		if f.family == "" {
			f.family = databasePorts[f.port]
		}
		if f.family == "" {
			first, _, _ := strings.Cut(f.host, ".")
			if hint := databaseHostRe.FindString(first); hint != "" {
				f.family = databaseFamily(hint)
			}
		}
		if f.family == "" {
			return dependencyFailure{}, false
		}
		return f, true
	}
	return dependencyFailure{}, false
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "::1" || host == "0.0.0.0" || strings.HasPrefix(host, "127.")
}

// connectEnvName prefers a database variable the app already sets for the same family.
func connectEnvName(family string, keys []string) string {
	for _, k := range keys {
		m := databaseEnvRe.FindStringSubmatch(k)
		if m == nil {
			continue
		}
		got := databaseFamily(m[1])
		sql := family == "postgres" || family == "mysql" || family == "database"
		if got == family || (got == "database" && sql) {
			return k
		}
	}
	if name, ok := databaseEnvNames[family]; ok {
		return name
	}
	return "DATABASE_URL"
}

func connectFix(envVar string) Fix {
	return Fix{
		Label:    "Connect a database as " + envVar,
		Kind:     FixManual,
		Changes:  []Change{{Field: ConnectionFieldPrefix + envVar}},
		Hint:     "Connect a managed database so its connection URL is injected as " + envVar + ", or correct the host the app uses.",
		Redeploy: true,
	}
}

func ruleDependency(in Input, lines []line) *Cause {
	i := slices.IndexFunc(lines, func(l line) bool { _, ok := parseDependency(in, l); return ok })
	if i < 0 {
		return nil
	}
	f, _ := parseDependency(in, lines[i])
	at := f.host
	if f.port > 0 {
		at = fmt.Sprintf("%s:%d", f.host, f.port)
	}
	problem := "the connection was refused"
	if f.dns {
		problem = "the host name did not resolve"
	}
	expl := fmt.Sprintf("The app could not reach a database at %s because %s.", at, problem)
	if f.dns && isExternalHost(f.host, in.Facts.Databases) {
		expl = fmt.Sprintf("The app could not reach a database at %s because the host name did not resolve. It is an external host, so check its spelling and public DNS.", at)
	}
	if isLoopback(f.host) {
		expl = fmt.Sprintf("The app could not reach a database at %s, and inside a container localhost means the app's own container, not the database.", at)
	}
	conf := ConfidenceMedium
	_, unhealthy := firstContains(lines, healthNeedles...)
	if unhealthy || (in.Facts.HasExit && in.Facts.ExitCode != 0) || (in.Crashloop != nil && in.Crashloop.Firing) || (in.Attempt != nil && in.Attempt.Status == "failed") {
		conf = ConfidenceHigh
	}
	return &Cause{
		Code:        CauseDependencyUnreachable,
		Title:       "App cannot reach its database",
		Explanation: expl,
		Confidence:  conf,
		Evidence:    []Signal{evidence(lines[i])},
		Fixes:       []Fix{connectFix(connectEnvName(f.family, in.Facts.EnvKeys))},
	}
}
