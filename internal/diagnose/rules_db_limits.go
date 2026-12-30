package diagnose

import (
	"regexp"
	"slices"
	"strings"
)

// Cause codes of a database out of connections and a host name that does not resolve.
const (
	CauseDatabaseConnectionLimit = "DATABASE_TOO_MANY_CONNECTIONS"
	CauseHostNotResolved         = "HOST_NOT_RESOLVED"
)

// DatabaseFact is a managed database the app already references and the host name it answers on.
type DatabaseFact struct {
	Name string
	Host string
}

var connectionLimitRe = regexp.MustCompile(`too many clients already|remaining connection slots are reserved|too many connections for (?:role|database)|ER_CON_COUNT_ERROR|(?i:FATAL:\s+too many connections)|\b(?:Error|ERROR) 1040\b|OperationalError.*Too many connections`)

var resolveFailureRes = []*regexp.Regexp{
	regexp.MustCompile(`getaddrinfo (?:ENOTFOUND|EAI_AGAIN) ([A-Za-z0-9._-]+)`),
	regexp.MustCompile(`lookup ([A-Za-z0-9._-]+)(?: on [0-9A-Fa-f.:\[\]]+)?: no such host`),
}

func ruleConnectionLimit(in Input, lines []line) *Cause {
	// ref: 1f8302f4fd74
	if in.Facts.BuildFailed {
		return nil
	}
	l, _, ok := firstMatch(lines, connectionLimitRe)
	if !ok {
		return nil
	}
	return &Cause{
		Code:        CauseDatabaseConnectionLimit,
		Title:       "Database has no free connections",
		Explanation: "The database refused a connection because its connection limit is used up. Every replica and worker keeps its own pool, so the total grows with them.",
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l)},
		Fixes:       []Fix{{Label: "Turn on the connection pooler", Kind: FixManual, Hint: poolerHint(in.Facts.Databases), Redeploy: true}},
	}
}

func poolerHint(dbs []DatabaseFact) string {
	name := "<database>"
	if len(dbs) == 1 {
		name = dbs[0].Name
	}
	return "For Postgres, run: databases pooler enable " + name + " (or enable the pooler on the database page), which shares a few server connections between many clients. Otherwise lower the pool size in the app."
}

// ruleHostNotResolved covers names that are not a database; those belong to ruleDependency.
func ruleHostNotResolved(in Input, lines []line) *Cause {
	if in.Facts.BuildFailed {
		return nil
	}
	for _, l := range lines {
		if _, database := parseDependency(in, l); database {
			return nil
		}
	}
	l, m, ok := firstMatchAny(logLines(lines), resolveFailureRes)
	if !ok || isLoopback(m[1]) {
		return nil
	}
	host := m[1]
	explanation := "The app could not resolve the host name " + host + "."
	hint := "Use the exact host name of the service. An app or database here is reached by its internal name, shown on its page."
	if isExternalHost(host, in.Facts.Databases) {
		explanation = "The app could not resolve " + host + ", an external host. It is outside this platform, so nothing here provides that name."
		hint = "Check the spelling and that the name exists in public DNS, then check that the server itself can resolve names."
	}
	return &Cause{
		Code:        CauseHostNotResolved,
		Title:       "Host name does not resolve",
		Explanation: explanation,
		Confidence:  ConfidenceMedium,
		Evidence:    []Signal{evidence(l)},
		Fixes:       []Fix{{Label: "Correct the host name " + host, Kind: FixManual, Hint: hint, Redeploy: true}},
	}
}

func isExternalHost(host string, dbs []DatabaseFact) bool {
	if !strings.Contains(host, ".") || slices.ContainsFunc(dbs, func(d DatabaseFact) bool { return d.Host == host }) {
		return false
	}
	return !strings.HasSuffix(host, ".internal") && !strings.HasSuffix(host, ".local")
}

// nameRealDatabaseHosts adds the app's own database host names to an unresolved short name.
func nameRealDatabaseHosts(causes []Cause, dbs []DatabaseFact) (old, updated string) {
	if len(dbs) == 0 {
		return "", ""
	}
	names := make([]string, 0, len(dbs))
	for _, d := range dbs {
		names = append(names, d.Host+" ("+d.Name+")")
	}
	note := " The database this app is linked to answers on " + strings.Join(names, ", ") + "."
	for i, c := range causes {
		dns := c.Code == CauseDependencyUnreachable && strings.Contains(c.Explanation, "did not resolve")
		if (!dns && c.Code != CauseHostNotResolved) || strings.Contains(c.Explanation, "external host") || strings.HasSuffix(c.Explanation, note) {
			continue
		}
		causes[i].Explanation = c.Explanation + note
		return c.Explanation, causes[i].Explanation
	}
	return "", ""
}
