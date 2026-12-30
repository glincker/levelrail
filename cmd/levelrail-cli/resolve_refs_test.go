package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NamesInsteadOfIDs(t *testing.T) {
	setTestHome(t, t.TempDir())
	var sent, list string
	var lists, channelLists int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/backup-targets"):
			lists++
			_, _ = w.Write([]byte(list))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/notification-channels"):
			channelLists++
			_, _ = w.Write([]byte(list))
		case r.Method == http.MethodPut || r.Method == http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			sent = string(body)
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)

	const two = `[{"id":"x1","name":"offsite"},{"id":"x2","name":"x1"}]`
	tests := []struct {
		name, list, value, wantSent, want string
		lists                             int
	}{
		{name: "name", list: two, value: "offsite", wantSent: `"target_id":"x1"`, lists: 1},
		{name: "id beats name", list: two, value: "x1", wantSent: `"target_id":"x1"`, lists: 1},
		{name: "id shape skips the list", list: two, value: "bkt_9", wantSent: `"target_id":"bkt_9"`},
		{name: "ambiguous", list: `[{"id":"x1","name":"a"},{"id":"x2","name":"a"}]`, value: "a", want: "x1, x2", lists: 1},
		{name: "unknown passes through", list: two, value: "offsit", wantSent: `"target_id":"offsit"`, want: `no backup target named "offsit", closest: offsite`, lists: 1},
		{name: "only one", list: `[{"id":"x1","name":"offsite"}]`, wantSent: `"target_id":"x1"`, want: "using backup target offsite, the only one", lists: 1},
		{name: "several without a terminal", list: two, want: "offsite (x1), x1 (x2)", lists: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sent, list, lists = "", tc.list, 0
			args := []string{"backups", "schedule", "set", "main", "--cron", "0 3 * * *", "--api-url", srv.URL, "--token", "t"}
			if tc.value != "" {
				args = append(args, "--target", tc.value)
			}
			var out, errb bytes.Buffer
			code := run("levelrail-cli-test", args, &out, &errb, envMap())
			if (code == exitOK) != (tc.wantSent != "") || !strings.Contains(sent, tc.wantSent) || !strings.Contains(errb.String(), tc.want) || lists != tc.lists || (tc.wantSent == "" && sent != "") {
				t.Errorf("code = %d, lists = %d, sent = %s\n%s", code, lists, sent, errb.String())
			}
		})
	}

	sent, list, lists = "", `[{"id":"x1","name":"ops"}]`, 0
	listsBefore := channelLists
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"apps", "alerts", "update", "web", "r1", "--channel-id", "", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
	if code != exitOK || channelLists != listsBefore || !strings.Contains(sent, `"channel_id":""`) {
		t.Errorf("detach: code = %d, channel lists = %d, sent = %s\n%s", code, channelLists, sent, errb.String())
	}
}

// Running each row proves the label is real, the flag exists as a string and the hook sees it.
func TestRefTable(t *testing.T) {
	setTestHome(t, t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"x1","name":"y1"}]`))
	}))
	t.Cleanup(srv.Close)
	tokenEnv := func(k string) (string, bool) { return "t", k == apiclient.EnvAPIToken }
	destructive := []string{"cancel", "clear", "delete", "detach", "promote", "prune", "purge", "remove", "restore", "retire", "revoke", "rm", "wipe"}
	for label, flags := range refFlags {
		for name, ref := range flags {
			args := append(strings.Fields(label), "--"+name, "zz-probe", "--api-url", srv.URL)
			var out, errb bytes.Buffer
			run("levelrail-cli-test", args, &out, &errb, tokenEnv)
			if !strings.Contains(errb.String(), `named "zz-probe"`) {
				t.Errorf("%s --%s is not resolved:\n%s", label, name, errb.String())
			}
			words := strings.FieldsFunc(label, func(r rune) bool { return r == ' ' || r == '-' })
			if ref.fillMissing && slices.ContainsFunc(words, func(w string) bool { return slices.Contains(destructive, w) }) {
				t.Errorf("%s must never fill --%s in", label, name)
			}
		}
	}
}

func TestRefFlags_NoFillAndCleanStdout(t *testing.T) {
	setTestHome(t, t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/notification-channels") || strings.HasSuffix(r.URL.Path, "/backup-targets") {
			_, _ = w.Write([]byte(`[{"id":"x1","name":"ops"}]`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	var out, errb bytes.Buffer
	run("levelrail-cli-test", []string{"alerts", "routes", "create", "--name", "n", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
	if strings.Contains(errb.String(), "the only one") {
		t.Errorf("an optional or conditional value was filled: %s", errb.String())
	}

	out.Reset()
	errb.Reset()
	code := run("levelrail-cli-test", []string{"backups", "schedule", "set", "main", "--cron", "0 3 * * *", "--target", "opz", "--json", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
	if code != exitOK || !json.Valid(out.Bytes()) || !strings.Contains(errb.String(), `named "opz"`) {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out.String(), errb.String())
	}
}

func TestRefFlags_BackupNowUsesOnlyTarget(t *testing.T) {
	setTestHome(t, t.TempDir())
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backup-targets") {
			_, _ = w.Write([]byte(`[{"id":"x1","name":"offsite"}]`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	for _, cmd := range []string{"app-volume-backups trigger web data", "apps backups run web db", "pitr base-backups trigger main"} {
		sent = ""
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", append(strings.Fields(cmd), "--api-url", srv.URL, "--token", "t"), &out, &errb, envMap())
		if code != exitOK || !strings.Contains(sent, `"x1"`) || !strings.Contains(errb.String(), "using backup target offsite") {
			t.Errorf("%s: code = %d, sent = %s\n%s", cmd, code, sent, errb.String())
		}
	}
}
