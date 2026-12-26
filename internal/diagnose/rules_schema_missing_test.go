package diagnose

import "testing"

func TestSchemaMissing(t *testing.T) {
	tests := []struct{ name, log, command string }{
		{"prisma", "PrismaClientKnownRequestError:\nThe table `public.users` does not exist in the current database.", "npx prisma migrate deploy"},
		{"django", "django.db.utils.ProgrammingError: relation \"users\" does not exist", "python manage.py migrate"},
		{"rails", `ActiveRecord::StatementInvalid (PG::UndefinedTable: ERROR:  relation "users" does not exist)`, "bin/rails db:migrate"},
		{"laravel", `SQLSTATE[42S02]: Base table or view not found: 1146 Table 'app.users' doesn't exist`, "php artisan migrate --force"},
		{"drizzle", "DrizzleQueryError: Failed query\nerror: relation \"users\" does not exist", "npx drizzle-kit migrate"},
		{"unknown", `ERROR: relation "users" does not exist`, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(Input{RecentLogLines: logs(tc.log)})
			if len(causes) == 0 || causes[0].Code != CauseSchemaMissing {
				t.Fatalf("causes = %v, want %s first", codes(causes), CauseSchemaMissing)
			}
			fix := causes[0].Fixes[0]
			if fix.Kind != FixInput || fix.Redeploy {
				t.Errorf("fix must stay a suggestion: kind %q redeploy %v", fix.Kind, fix.Redeploy)
			}
			if got := fix.Changes[0].To; got != tc.command {
				t.Errorf("command = %q, want %q", got, tc.command)
			}
		})
	}
}

func TestSchemaMissingIgnoresColumnErrors(t *testing.T) {
	log := `ERROR: column "age" of relation "users" does not exist`
	for _, c := range Analyze(Input{RecentLogLines: logs(log)}) {
		if c.Code == CauseSchemaMissing {
			t.Errorf("%q matched", log)
		}
	}
}
