package diagnose

import (
	"fmt"
	"regexp"
	"strings"
)

// CauseSchemaMissing is an app querying a database no migration has run on.
const CauseSchemaMissing = "SCHEMA_MISSING"

// PreDeployField is the Change field a migration suggestion fills.
const PreDeployField = "hooks.pre_deploy"

var schemaMissingRes = []*regexp.Regexp{
	regexp.MustCompile(`relation "([^"]+)" does not exist`),
	regexp.MustCompile("[Tt]he table `([^`]+)` does not exist in the current database"),
	regexp.MustCompile(`Table '([^']+)' doesn't exist`),
	regexp.MustCompile(`no such table: ([A-Za-z0-9_.]+)`),
}

// Lowercase markers, most specific first: a driver error alone does not name the framework.
var migrationTools = []struct {
	markers []string
	command string
}{
	{[]string{"prisma"}, "npx prisma migrate deploy"},
	{[]string{"drizzle"}, "npx drizzle-kit migrate"},
	{[]string{"django"}, "python manage.py migrate"},
	{[]string{"illuminate\\", "laravel", "sqlstate["}, "php artisan migrate --force"},
	{[]string{"activerecord", "active_record", "pg::undefinedtable"}, "bin/rails db:migrate"},
}

func ruleSchemaMissing(in Input, lines []line) *Cause {
	// ref: 0a8faa2064e6
	if in.Facts.BuildFailed {
		return nil
	}
	for _, l := range lines {
		// A missing column reports its relation too, which a first migration does not fix.
		if l.source != "logs" || strings.Contains(l.text, `" of relation "`) {
			continue
		}
		for _, re := range schemaMissingRes {
			m := re.FindStringSubmatch(l.text)
			if m == nil {
				continue
			}
			command := migrationCommand(lines)
			hint := "Put your migration command in the pre-deploy field. Nothing runs until you apply it and deploy."
			if command != "" {
				hint = "Suggested: " + command + ". Check it before applying. Nothing runs until you deploy."
			}
			return &Cause{
				Code:        CauseSchemaMissing,
				Title:       "The database has no tables yet",
				Explanation: fmt.Sprintf("The app asked for the table %q and it does not exist. The database was reached, but migrations have not run on it.", m[1]),
				Confidence:  ConfidenceHigh,
				Evidence:    []Signal{evidence(l)},
				Fixes: []Fix{{
					Label:   "Run migrations before each deploy",
					Kind:    FixInput,
					Changes: []Change{{Field: PreDeployField, To: command, NeedsInput: true}},
					Hint:    hint,
				}},
			}
		}
	}
	return nil
}

func migrationCommand(lines []line) string {
	for _, tool := range migrationTools {
		if _, ok := firstContains(lines, tool.markers...); ok {
			return tool.command
		}
	}
	return ""
}
