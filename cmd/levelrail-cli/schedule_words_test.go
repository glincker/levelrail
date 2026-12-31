package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestScheduleToCron(t *testing.T) {
	for in, want := range map[string]string{
		"every 15 minutes":          "*/15 * * * *",
		"every minute":              "* * * * *",
		"every 6 hours":             "0 */6 * * *",
		"every 24 hours":            "0 0 * * *",
		"hourly":                    "0 * * * *",
		"daily at 3am":              "0 3 * * *",
		"every day at 03:00":        "0 3 * * *",
		"weekdays at 9:30":          "30 9 * * 1-5",
		"weekends at 8":             "0 8 * * 0,6",
		"mondays at 14:00":          "0 14 * * 1",
		"mon,wed,fri at 6pm":        "0 18 * * 1,3,5",
		"Mon, Wed at 12am":          "0 0 * * 1,3",
		"monthly on the 1st at 2am": "0 2 1 * *",
		"every sunday at 4am":       "0 4 * * 0",
		"*/5 * * * *":               "*/5 * * * *",
		"0 9 * * MON-FRI":           "0 9 * * MON-FRI",
		"@daily":                    "@daily",
		"@every 90m":                "@every 90m",
		"not-a-cron":                "not-a-cron",
		"":                          "",
	} {
		if got, err := scheduleToCron(in); err != nil || got != want {
			t.Errorf("scheduleToCron(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"every 7 minutes":            `"every 6 minutes" or "every 10 minutes"`,
		"every 45 minutes":           `"every 30 minutes" or "every 60 minutes"`,
		"every 5 hours":              `"every 4 hours" or "every 6 hours"`,
		"monthly on the 31st at 2am": `"monthly on the 28th"`,
		"weekdays":                   "weekdays at 9:30",
		"now and then":               "weekdays at 9:30",
		"daily at 25:00":             "weekdays at 9:30",
		"daily at 13pm":              "weekdays at 9:30",
	} {
		if got, err := scheduleToCron(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("scheduleToCron(%q) = %q, %v, want an error naming %s", in, got, err, want)
		}
	}
}

func TestScheduleWords_SentAsCron(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		_, _ = w.Write([]byte(`{"id":"sch_1","name":"night","timezone":"Europe/Berlin","sleep_cron":"30 9 * * 1-5"}`))
	}))
	t.Cleanup(srv.Close)

	stdout, stderr := runCLIExpectOK(t, []string{"sleep", "schedule", "create", "--name", "night", "--sleep-cron", "weekdays at 9:30", "--apps", "shop", "--json", "--api-url", srv.URL})

	if !strings.Contains(sent, `"30 9 * * 1-5"`) || strings.Contains(sent, "weekdays") {
		t.Errorf("request = %s, want cron only", sent)
	}
	if !strings.Contains(stderr, `schedule: weekdays at 9:30 = "30 9 * * 1-5" (Europe/Berlin), next run `) || strings.Contains(stdout, "schedule:") {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}

	var line bytes.Buffer
	scheduleNote{words: "daily at 3am", cron: "0 3 * * *"}.printAt(&line, "", time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	if want := "schedule: daily at 3am = \"0 3 * * *\" (UTC), next run Wed 30 Dec 03:00\n"; line.String() != want {
		t.Errorf("line = %q, want %q", line.String(), want)
	}
}

func TestScheduleWords_ErrorNamesTheFlag(t *testing.T) {
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"sleep", "schedule", "create", "--name", "night", "--sleep-cron", "daily at 7pm", "--wake-cron", "now and then", "--apps", "shop", "--api-url", "http://127.0.0.1:1", "--token", "t"}, &out, &errb, envMap())
	if code != exitValidation || !strings.Contains(errb.String(), `--wake-cron: cannot read the schedule "now and then"`) || strings.Contains(errb.String(), "--sleep-cron") {
		t.Errorf("code = %d, stderr = %q", code, errb.String())
	}
}
