package appwizard

import "testing"

func TestSuggestMigration(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		pkg   string
		dir   string
		want  string
	}{
		{"prisma", []string{"prisma/schema.prisma", "prisma/migrations/1/migration.sql"}, "", "", "prisma"},
		{"prisma without migrations", []string{"prisma/schema.prisma"}, "", "", ""},
		{"drizzle in a subfolder", []string{"api/drizzle.config.ts"}, "", "api", "drizzle"},
		{"rails", []string{"bin/rails", "db/migrate/1_init.rb"}, "", "", "rails"},
		{"django", []string{"manage.py", "blog/migrations/0001_initial.py"}, "", "", "django"},
		{"already on start", []string{"drizzle.config.ts"}, `{"scripts":{"start":"drizzle-kit migrate && node ."}}`, "", ""},
	}
	for _, tc := range tests {
		read := func(string) (string, bool) { return tc.pkg, tc.pkg != "" }
		got := SuggestMigration(tc.paths, read, tc.dir)
		framework := ""
		if got != nil {
			framework = got.Framework
		}
		if framework != tc.want {
			t.Errorf("%s: framework = %q, want %q", tc.name, framework, tc.want)
		}
	}
}
