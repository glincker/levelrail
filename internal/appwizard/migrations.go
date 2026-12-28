package appwizard

import (
	"encoding/json"
	"path"
	"strings"
)

// Migration is a proposed pre-deploy command and the file that suggested it.
type Migration struct {
	Framework string `json:"framework"`
	Command   string `json:"command"`
	Evidence  string `json:"evidence"`
}

// SuggestMigration proposes the schema migration command of the app in dir.
// It returns nil when nothing is certain or the app already migrates on start.
func SuggestMigration(paths []string, read func(p string) (string, bool), dir string) *Migration {
	// ref: c3812be7dee3
	prefix := strings.Trim(dir, "/")
	if prefix != "" {
		prefix += "/"
	}
	has := map[string]bool{}
	var rels []string
	for _, p := range paths {
		if rel, ok := strings.CutPrefix(p, prefix); ok {
			has[rel] = true
			rels = append(rels, rel)
		}
	}
	if read != nil {
		if raw, ok := read(prefix + "package.json"); ok && startMigrates(raw) {
			return nil
		}
	}
	under := func(match func(string) bool) bool {
		for _, rel := range rels {
			if match(rel) {
				return true
			}
		}
		return false
	}
	found := func(framework, command, evidence string) *Migration {
		return &Migration{Framework: framework, Command: command, Evidence: prefix + evidence}
	}
	if has["prisma/schema.prisma"] && under(func(p string) bool { return strings.HasPrefix(p, "prisma/migrations/") }) {
		return found("prisma", "npx prisma migrate deploy", "prisma/schema.prisma")
	}
	for _, name := range []string{"drizzle.config.ts", "drizzle.config.js", "drizzle.config.mjs"} {
		if has[name] {
			return found("drizzle", "npx drizzle-kit migrate", name)
		}
	}
	if has["bin/rails"] && under(func(p string) bool { return strings.HasPrefix(p, "db/migrate/") }) {
		return found("rails", "bin/rails db:migrate", "bin/rails")
	}
	if has["manage.py"] && under(func(p string) bool {
		return path.Base(path.Dir(p)) == "migrations" && strings.HasSuffix(p, ".py") && path.Base(p) != "__init__.py"
	}) {
		return found("django", "python manage.py migrate", "manage.py")
	}
	return nil
}

func startMigrates(packageJSON string) bool {
	var p struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &p); err != nil {
		return false
	}
	return strings.Contains(p.Scripts["start"]+" "+p.Scripts["prestart"], "migrat")
}
