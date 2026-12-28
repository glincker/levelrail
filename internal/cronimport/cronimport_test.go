package cronimport

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name, line        string
		system            bool
		schedule, command string
		reason            string
	}{
		{name: "plain", line: "*/5 * * * * /usr/bin/php  artisan  run", schedule: "*/5 * * * *", command: "/usr/bin/php  artisan  run"},
		{name: "macro", line: "@daily backup.sh >> /tmp/b.log 2>&1", schedule: "@daily", command: "backup.sh >> /tmp/b.log 2>&1"},
		{name: "names", line: "0 3 * jan MON-fri report", schedule: "0 3 * 1 1-5", command: "report"},
		{name: "tabs and controls", line: "0\t3 * * *\techo \x1b[31mhi\x07\r", schedule: "0 3 * * *", command: "echo hi"},
		{name: "escaped percent", line: `0 1 * * * date +\%F`, schedule: "0 1 * * *", command: "date +%F"},
		{name: "input percent", line: "0 1 * * * mail bob%hello", reason: "unescaped %"},
		{name: "reboot", line: "@reboot start.sh", reason: "@reboot"},
		{name: "unknown macro", line: "@often x", reason: "not supported"},
		{name: "bad field", line: "0 1 L * * x", reason: "not supported"},
		{name: "too short", line: "0 1 * *", reason: "not supported"},
		{name: "no command", line: "0 1 * * *", reason: "no command"},
		{name: "step day with weekday", line: "0 1 */2 * 1 x", reason: "*/step"},
		{name: "system", line: "17 * * * * root run-parts /etc/cron.hourly", system: true, schedule: "17 * * * *", command: "run-parts /etc/cron.hourly"},
		{name: "system without flag", line: "17 * * * * root run-parts x", reason: "--system"},
		{name: "system no command", line: "@daily root", system: true, reason: "no command"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Parse("# comment\n\n"+c.line+"\n", c.system)
			if c.reason != "" {
				if len(got.Entries) != 0 || len(got.Skipped) != 1 || got.Skipped[0].Line != 3 || !strings.Contains(got.Skipped[0].Reason, c.reason) {
					t.Fatalf("got %+v, want line 3 skipped with %q", got, c.reason)
				}
				return
			}
			if len(got.Entries) != 1 || got.Entries[0].Schedule != c.schedule || got.Entries[0].Command != c.command {
				t.Fatalf("got %+v, want %q %q", got, c.schedule, c.command)
			}
		})
	}
}

func TestParseEnvNamesOnlyAndJobNames(t *testing.T) {
	got := Parse("PATH=/opt/bin\nMAILTO = \"a@b.c\"\nCRON_TZ=Europe/Paris\n@daily x\n", false)
	if !reflect.DeepEqual(got.Envs, []string{"PATH", "MAILTO", "CRON_TZ"}) || got.Entries[0].AfterCronTZ != 3 {
		t.Fatalf("got %+v", got)
	}
	for command, prefix := range map[string]string{
		"PGPASSWORD=hunter2 pg_dump db":       "cron-",
		`TOKEN="a hunter2" run`:               "cron-",
		"cd /srv/app && ./Sync.sh -phunter2":  "sync-sh-",
		"/usr/bin/" + strings.Repeat("a", 90): "aaaa",
	} {
		name := JobName("@daily", command)
		if !strings.HasPrefix(name, prefix) || strings.Contains(name, "hunter2") || len(name) > 63 {
			t.Errorf("name for %q = %q", command, name)
		}
	}
}

func TestPathOutside(t *testing.T) {
	mounts := []string{"/data"}
	for command, want := range map[string]bool{
		"cp /data/a /data/b > /dev/null": false,
		"curl https://example.com/x":     false,
		"bin/run --out=/var/log/x":       true,
		"cat /database/x":                true,
	} {
		if got := PathOutside(command, mounts); got != want {
			t.Errorf("%q = %t, want %t", command, got, want)
		}
	}
}

func TestPlanKeepsDroppedUserAndEnvOnce(t *testing.T) {
	parsed := Parse("A=1\nA=2\n@daily postgres dump\n", true)
	jobs, _ := Plan(parsed, Options{Location: time.UTC, Now: time.Unix(0, 0)})
	if !reflect.DeepEqual(parsed.Envs, []string{"A"}) || len(jobs) != 1 || jobs[0].User != "postgres" || jobs[0].Command != "dump" {
		t.Fatalf("envs = %v, jobs = %+v", parsed.Envs, jobs)
	}
}

func TestPlanCodes(t *testing.T) {
	parsed := Parse("@reboot a\n@daily b\n@daily b\nCRON_TZ=Europe/Paris\n@daily c\n", false)
	jobs, skipped := Plan(parsed, Options{Location: time.UTC, Now: time.Unix(0, 0), Existing: []string{JobName("@daily", "b")}})
	if len(jobs) != 1 || !jobs[0].Exists || len(skipped) != 3 {
		t.Fatalf("jobs = %+v, skipped = %+v", jobs, skipped)
	}
	for i, want := range []Skip{{Line: 1, Code: CodeReboot}, {Line: 3, Code: CodeDuplicate, Ref: 2}, {Line: 5, Code: CodeCronTZ, Ref: 4}} {
		if got := skipped[i]; got.Line != want.Line || got.Code != want.Code || got.Ref != want.Ref {
			t.Errorf("skip %d = %+v, want %+v", i, got, want)
		}
	}
}
