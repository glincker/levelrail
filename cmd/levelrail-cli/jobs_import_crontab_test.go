package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestParseCrontab(t *testing.T) {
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
			got := parseCrontab("# comment\n\n"+c.line+"\n", c.system)
			if c.reason != "" {
				if len(got.entries) != 0 || len(got.skipped) != 1 || got.skipped[0].Line != 3 || !strings.Contains(got.skipped[0].Reason, c.reason) {
					t.Fatalf("got %+v, want line 3 skipped with %q", got, c.reason)
				}
				return
			}
			if len(got.entries) != 1 || got.entries[0].schedule != c.schedule || got.entries[0].command != c.command {
				t.Fatalf("got %+v, want %q %q", got, c.schedule, c.command)
			}
		})
	}
}

func TestParseCrontabEnvNamesOnlyAndJobNames(t *testing.T) {
	got := parseCrontab("PATH=/opt/bin\nMAILTO = \"a@b.c\"\nCRON_TZ=Europe/Paris\n@daily x\n", false)
	if !reflect.DeepEqual(got.envs, []string{"PATH", "MAILTO", "CRON_TZ"}) || got.entries[0].afterCronTZ != 3 {
		t.Fatalf("got %+v", got)
	}
	for command, prefix := range map[string]string{
		"PGPASSWORD=hunter2 pg_dump db":       "cron-",
		`TOKEN="a hunter2" run`:               "cron-",
		"cd /srv/app && ./Sync.sh -phunter2":  "sync-sh-",
		"/usr/bin/" + strings.Repeat("a", 90): "aaaa",
	} {
		name := crontabJobName("@daily", command)
		if !strings.HasPrefix(name, prefix) || strings.Contains(name, "hunter2") || len(name) > 63 {
			t.Errorf("name for %q = %q", command, name)
		}
	}
}

func TestCrontabPathOutside(t *testing.T) {
	volumes := []apiclient.AppVolumeResource{{Name: "data", ContainerPath: "/data"}}
	for command, want := range map[string]bool{
		"cp /data/a /data/b > /dev/null": false,
		"curl https://example.com/x":     false,
		"bin/run --out=/var/log/x":       true,
		"cat /database/x":                true,
	} {
		if got := crontabPathOutside(command, volumes); got != want {
			t.Errorf("%q = %t, want %t", command, got, want)
		}
	}
}

type crontabFake struct {
	jobs  []scheduledTaskRequest
	limit int
}

func (f *crontabFake) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost:
			if f.limit > 0 && len(f.jobs) >= f.limit {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"app already has 1 jobs, the limit (APP_JOBS_MAX_PER_APP)\u001b[2J"}`))
				return
			}
			var req scheduledTaskRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.jobs = append(f.jobs, req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(scheduledTaskResource{ID: "sct_1", Name: req.Name})
		case strings.HasSuffix(r.URL.Path, "/jobs"):
			out := []scheduledTaskResource{}
			for _, j := range f.jobs {
				out = append(out, scheduledTaskResource{Name: j.Name})
			}
			_ = json.NewEncoder(w).Encode(out)
		default:
			_ = json.NewEncoder(w).Encode(appResource{})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func importCrontab(t *testing.T, srv *httptest.Server, crontab string, args ...string) (int, string, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "crontab")
	if err := os.WriteFile(file, []byte(crontab), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	args = append([]string{"web", "--file", file, "--api-url", srv.URL}, args...)
	code := runJobsImportCrontab("levelrail-cli-test", args, strings.NewReader(""), &stdout, &stderr, envMap())
	return code, stdout.String(), stderr.String()
}

func TestJobsImportCrontab_CreatesDisabledThenSkipsExisting(t *testing.T) {
	fake := &crontabFake{}
	srv := fake.server(t)
	crontab := "MAILTO=secret@example.com\n0 3 * * * date +\\%F\n@reboot boot.sh\n"

	code, out, errOut := importCrontab(t, srv, crontab, "--yes")
	if code != exitOK || len(fake.jobs) != 1 {
		t.Fatalf("code = %d, jobs = %+v, stderr = %s", code, fake.jobs, errOut)
	}
	job := fake.jobs[0]
	if job.Enabled || job.Timezone != "UTC" || !reflect.DeepEqual(job.Command, []string{"sh", "-c", "date +%F"}) {
		t.Errorf("job = %+v", job)
	}
	for _, want := range []string{"MAILTO", "UTC", "line 3: @reboot", "jobs enable web " + job.Name} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "secret@example.com") {
		t.Errorf("env value printed: %s", out)
	}

	code, out, _ = importCrontab(t, srv, crontab, "--yes")
	if code != exitOK || len(fake.jobs) != 1 || !strings.Contains(out, "exists, skipped") {
		t.Errorf("second run: code = %d, jobs = %d, out = %s", code, len(fake.jobs), out)
	}
}

func TestJobsImportCrontab_SystemEnableTimezone(t *testing.T) {
	fake := &crontabFake{}
	code, _, errOut := importCrontab(t, fake.server(t), "CRON_TZ=Europe/Paris\n@daily root backup\n",
		"--system", "--enable", "--timezone", "Europe/Paris", "--yes")
	if code != exitOK || len(fake.jobs) != 1 {
		t.Fatalf("code = %d, jobs = %+v, stderr = %s", code, fake.jobs, errOut)
	}
	if j := fake.jobs[0]; !j.Enabled || j.Timezone != "Europe/Paris" || j.Command[2] != "backup" {
		t.Errorf("job = %+v", j)
	}
}

func TestJobsImportCrontab_LimitReportsCreated(t *testing.T) {
	fake := &crontabFake{limit: 1}
	code, out, errOut := importCrontab(t, fake.server(t), "@daily one\n@daily two\n", "--yes")
	if code == exitOK || !strings.Contains(out, "created 1 jobs") || !strings.Contains(errOut, "APP_JOBS_MAX_PER_APP") {
		t.Fatalf("code = %d, out = %s, stderr = %s", code, out, errOut)
	}
	if strings.Contains(errOut, "[2J") {
		t.Errorf("server escape printed: %q", errOut)
	}
}

func TestJobsImportCrontab_NothingCreated(t *testing.T) {
	cases := []struct {
		name string
		args []string
		ok   bool
		want string
	}{
		{name: "no terminal without --yes", want: "--yes"},
		{name: "dry run", args: []string{"--dry-run"}, ok: true, want: "dry run"},
		{name: "bad zone", args: []string{"--timezone", "Mars/Base"}, want: "time zone"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &crontabFake{}
			code, out, errOut := importCrontab(t, fake.server(t), "@daily one\n", c.args...)
			if (code == exitOK) != c.ok || len(fake.jobs) != 0 || !strings.Contains(out+errOut, c.want) {
				t.Errorf("code = %d, jobs = %d, out = %s, stderr = %s", code, len(fake.jobs), out, errOut)
			}
		})
	}
}
