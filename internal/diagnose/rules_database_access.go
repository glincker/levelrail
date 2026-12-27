package diagnose

import (
	"regexp"
	"slices"
)

type databaseAccess struct {
	code  string
	title string
	text  string
}

var (
	accessRefused = databaseAccess{CauseDatabaseAuthFailed, "Database refused the login", "The database was reached but refused the app's user name or password."}
	accessMissing = databaseAccess{CauseDatabaseMissing, "Database does not exist", "The database server was reached but the database the app asks for does not exist."}
	accessTLS     = databaseAccess{CauseDatabaseTLSRequired, "Database requires a TLS connection", "The database refused the connection because it was not encrypted. Turn on TLS in the app's database connection settings."}
)

// Patterns stay driver specific so an app's own login failures are not blamed on a database.
var databaseAccessRes = []struct {
	re     *regexp.Regexp
	family string
	kind   databaseAccess
}{
	// Before the login patterns: pg_hba reports a missing TLS layer as a rejected entry.
	{regexp.MustCompile(`no pg_hba\.conf entry for .*(?:SSL off|no encryption)`), "postgres", accessTLS},
	{regexp.MustCompile(`require_secure_transport=ON`), "mysql", accessTLS},
	{regexp.MustCompile(`password authentication failed for user`), "postgres", accessRefused},
	{regexp.MustCompile(`Access denied for user '[^']*'@'[^']*' \(using password`), "mysql", accessRefused},
	{regexp.MustCompile(`(?:Mongo\w*Error|\(AuthenticationFailed\)|SCRAM).*(?i:authentication failed)`), "mongo", accessRefused},
	{regexp.MustCompile(`\b(?:WRONGPASS invalid username-password|NOAUTH Authentication required|ERR invalid password)`), "redis", accessRefused},
	{regexp.MustCompile(`database "[^"]+" does not exist`), "postgres", accessMissing},
	{regexp.MustCompile(`Unknown database '[^']+'`), "mysql", accessMissing},
	{regexp.MustCompile(`ERR DB index is out of range`), "redis", accessMissing},
}

func ruleDatabaseAccess(in Input, lines []line) *Cause {
	// ref: 4ba2e84c7440
	if in.Facts.BuildFailed {
		return nil
	}
	for _, d := range databaseAccessRes {
		i := slices.IndexFunc(lines, func(l line) bool { return l.source == "logs" && d.re.MatchString(l.text) })
		if i < 0 {
			continue
		}
		return &Cause{
			Code:        d.kind.code,
			Title:       d.kind.title,
			Explanation: d.kind.text,
			Confidence:  ConfidenceHigh,
			Evidence:    []Signal{evidence(lines[i])},
			Fixes:       []Fix{connectFix(connectEnvName(d.family, in.Facts.EnvKeys))},
		}
	}
	return nil
}
