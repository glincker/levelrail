package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

const mailImportTestPassword = "generated-pw-"

type mailImportFake struct {
	mu      sync.Mutex
	boxes   []string
	aliases []apiclient.MailAlias
	writes  []string
	// status makes the create of this address fail; applied says the mailbox is made anyway.
	status   map[string]int
	applied  bool
	onCreate func(address string)
}

func (f *mailImportFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method + " " + r.URL.Path {
	case "GET /api/v1/mail/domains":
		_ = json.NewEncoder(w).Encode([]apiclient.MailDomain{{Domain: "example.com", TeamID: "t1"}})
	case "GET /api/v1/mail/mailboxes":
		out := []apiclient.Mailbox{}
		for _, a := range f.boxes {
			out = append(out, apiclient.Mailbox{Address: a, TeamID: "t1"})
		}
		_ = json.NewEncoder(w).Encode(out)
	case "GET /api/v1/mail/aliases":
		_ = json.NewEncoder(w).Encode(f.aliases)
	case "POST /api/v1/mail/mailboxes":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		address := body["address"]
		f.writes = append(f.writes, address)
		if f.onCreate != nil {
			f.onCreate(address)
		}
		if code := f.status[address]; code != 0 {
			if f.applied {
				f.boxes = append(f.boxes, address)
			}
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"error":"no\u001b[31m luck"}`))
			return
		}
		f.boxes = append(f.boxes, address)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(apiclient.MailboxSecret{Password: mailImportTestPassword + address}) //nolint:gosec // G117: fake server answer with a test value
	case "POST /api/v1/mail/aliases":
		var a apiclient.MailAlias
		_ = json.NewDecoder(r.Body).Decode(&a)
		f.writes = append(f.writes, a.Address)
		f.aliases = append(f.aliases, a)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(a)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func runMailImportTest(t *testing.T, f *mailImportFake, list string, extra ...string) (int, mailImportResult, string) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	args := append([]string{"--file", "-", "--api-url", srv.URL, "--token", "test", "--json"}, extra...)
	var stdout, stderr bytes.Buffer
	code := runMailMailboxesImport("levelrail-cli", args, strings.NewReader(list), &stdout, &stderr, func(string) (string, bool) { return "", false })
	var res mailImportResult
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
			t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
		}
	}
	return code, res, stdout.String() + stderr.String()
}

func mailImportStatuses(res mailImportResult) []string {
	var out []string
	for _, r := range res.Rows {
		out = append(out, r.Status)
	}
	return out
}

func TestMailImportPlanRefusals(t *testing.T) {
	list := "address,targets\n" +
		"jo@example.com,\n" +
		"JO@example.com,\n" +
		"*@example.com,\n" +
		"sam@other.org,\n" +
		"old@example.com,\n" +
		"a@example.com,b@example.com\n" +
		"b@example.com,a@example.com\n" +
		"c@example.com,ghost@example.com\n" +
		"team@example.com,jo@example.com;old@example.com\n" +
		"not-an-address-s3cret,\n" +
		"d@example.com,,s3cret\n"
	f := &mailImportFake{boxes: []string{"old@example.com"}}
	code, res, out := runMailImportTest(t, f, list, "--dry-run")
	want := []string{mailImportCreate, mailImportRefused, mailImportRefused, mailImportRefused, mailImportExists, mailImportRefused, mailImportRefused, mailImportRefused, mailImportCreate, mailImportRefused, mailImportRefused}
	if got := mailImportStatuses(res); !slices.Equal(got, want) {
		t.Fatalf("statuses = %v, want %v", got, want)
	}
	if code != exitValidation || len(f.writes) != 0 || strings.Contains(out, "s3cret") {
		t.Fatalf("code=%d writes=%v output=%s", code, f.writes, out)
	}
}

func TestMailImportRefusesWholeList(t *testing.T) {
	existing := filepath.Join(t.TempDir(), "passwords.csv")
	if err := os.WriteFile(existing, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		list string
		args []string
	}{
		"password column": {"address,password\njo@example.com,s3cret\n", []string{"--dry-run"}},
		"no header":       {"jo@example.com,s3cret\n", []string{"--dry-run"}},
		"no output":       {"address\njo@example.com\n", []string{"--yes"}},
		"file exists":     {"address\njo@example.com\n", []string{"--yes", "--passwords-out", existing}},
		"no yes":          {"address\njo@example.com\n", []string{"--print-passwords"}},
		"query":           {"address\njo@example.com\n", []string{"--yes", "--print-passwords", "--query", "dry_run"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &mailImportFake{}
			code, _, out := runMailImportTest(t, f, tc.list, tc.args...)
			if code != exitValidation || len(f.writes) != 0 || strings.Contains(out, "s3cret") {
				t.Fatalf("code=%d writes=%v output=%s", code, f.writes, out)
			}
		})
	}
	if b, err := os.ReadFile(existing); err != nil || string(b) != "keep" { //nolint:gosec // G304: a file in the test temp folder
		t.Fatalf("existing file changed: %q %v", b, err)
	}
}

func TestMailImportApply(t *testing.T) {
	list := "address,targets\nteam@example.com,a@example.com\na@example.com,\nb@example.com,\nc@example.com,\n"
	cases := map[string]struct {
		status  int
		applied bool
		code    int
		want    []string
		saved   []string
	}{
		"all made":        {code: exitOK, want: []string{mailImportCreated, mailImportCreated, mailImportCreated, mailImportCreated}, saved: []string{"a", "b", "c"}},
		"refused":         {status: 400, code: exitAPIError, want: []string{mailImportCreated, mailImportCreated, mailImportRefused, mailImportCreated}, saved: []string{"a", "c"}},
		"forbidden stops": {status: 403, code: exitAPIError, want: []string{mailImportNotTried, mailImportCreated, mailImportRefused, mailImportNotTried}, saved: []string{"a"}},
		"rate limited":    {status: 429, code: exitAPIError, want: []string{mailImportNotTried, mailImportCreated, mailImportRefused, mailImportNotTried}, saved: []string{"a"}},
		"made but 502":    {status: 502, applied: true, code: exitNetwork, want: []string{mailImportCreated, mailImportCreated, mailImportUnclear, mailImportCreated}, saved: []string{"a", "c"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "passwords.csv")
			f := &mailImportFake{status: map[string]int{"b@example.com": tc.status}, applied: tc.applied}
			code, res, out := runMailImportTest(t, f, list, "--yes", "--passwords-out", path)
			if got := mailImportStatuses(res); code != tc.code || !slices.Equal(got, tc.want) {
				t.Fatalf("code=%d statuses=%v\n%s", code, got, out)
			}
			if strings.Contains(out, mailImportTestPassword) || strings.Contains(out, "\x1b") {
				t.Fatalf("output leaks: %s", out)
			}
			want := "address,password\n"
			for _, n := range tc.saved {
				want += n + "@example.com," + mailImportTestPassword + n + "@example.com\n"
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != want { //nolint:gosec // G304: a file in the test temp folder
				t.Fatalf("file = %q %v, want %q", b, err, want)
			}
			if n := strings.Count(strings.Join(f.writes, " "), "b@example.com"); n != 1 {
				t.Fatalf("b was sent %d times", n)
			}
		})
	}
}

func TestMailImportRepeatIsSafe(t *testing.T) {
	list := "address,targets\na@example.com,\nteam@example.com,a@example.com\n"
	f := &mailImportFake{}
	if code, _, out := runMailImportTest(t, f, list, "--yes", "--print-passwords"); code != exitOK || !strings.Contains(out, mailImportTestPassword) {
		t.Fatalf("first run code=%d %s", code, out)
	}
	path := filepath.Join(t.TempDir(), "passwords.csv")
	code, res, out := runMailImportTest(t, f, list, "--yes", "--passwords-out", path)
	if code != exitOK || !slices.Equal(mailImportStatuses(res), []string{mailImportExists, mailImportExists}) || len(f.writes) != 2 {
		t.Fatalf("second run code=%d writes=%v %s", code, f.writes, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a password file was made with nothing to put in it: %v", err)
	}
}

type mailImportOutput struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *mailImportOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *mailImportOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

// runMailImportText runs without --json, so the output is the terminal form.
func runMailImportText(t *testing.T, f *mailImportFake, list string, stdout *mailImportOutput, extra ...string) int {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	args := append([]string{"--file", "-", "--api-url", srv.URL, "--token", "test"}, extra...)
	var stderr bytes.Buffer
	return runMailMailboxesImport("levelrail-cli", args, strings.NewReader(list), stdout, &stderr, func(string) (string, bool) { return "", false })
}

func TestMailImportPrintPasswordsOutputForms(t *testing.T) {
	list := "address\na@example.com\n"
	for _, form := range []string{"name", "text", "ndjson", "custom-columns=A:.dry_run", "jsonpath={.dry_run}", "template={{.DryRun}}", "template={{"} {
		f := &mailImportFake{}
		if code := runMailImportText(t, f, list, &mailImportOutput{}, "--yes", "--print-passwords", "--output", form); code != exitValidation || len(f.writes) != 0 {
			t.Fatalf("%s: code=%d writes=%v", form, code, f.writes)
		}
	}
	saved := defaultOutput
	t.Cleanup(func() { defaultOutput = saved })
	defaultOutput = "name"
	f := &mailImportFake{}
	if code := runMailImportText(t, f, list, &mailImportOutput{}, "--yes", "--print-passwords"); code != exitValidation || len(f.writes) != 0 {
		t.Fatalf("saved default: code=%d writes=%v", code, f.writes)
	}
}

func TestMailImportPrintsEachPasswordAsItArrives(t *testing.T) {
	out := &mailImportOutput{}
	seen := false
	f := &mailImportFake{onCreate: func(address string) {
		if address == "b@example.com" {
			seen = strings.Contains(out.String(), mailImportTestPassword+"a@example.com")
		}
	}}
	code := runMailImportText(t, f, "address\na@example.com\nb@example.com\n", out, "--yes", "--print-passwords")
	if code != exitOK || !seen || strings.Count(out.String(), mailImportTestPassword+"a@example.com") != 1 {
		t.Fatalf("code=%d seen=%v\n%s", code, seen, out.String())
	}
}

func TestMailImportInterrupted(t *testing.T) {
	saved := mailImportSignals
	t.Cleanup(func() { mailImportSignals = saved })
	list := "address,targets\na@example.com,\nb@example.com,\nteam@example.com,a@example.com\n"
	path := filepath.Join(t.TempDir(), "passwords.csv")
	for name, args := range map[string][]string{
		"file":  {"--yes", "--passwords-out", path},
		"print": {"--yes", "--print-passwords"},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		mailImportSignals = func() (context.Context, context.CancelFunc) { return ctx, cancel }
		f := &mailImportFake{onCreate: func(string) { cancel() }}
		code, res, out := runMailImportTest(t, f, list, args...)
		want := []string{mailImportCreated, mailImportNotTried, mailImportNotTried}
		if code != exitNetwork || !slices.Equal(mailImportStatuses(res), want) || len(f.writes) != 1 {
			t.Fatalf("%s: code=%d writes=%v\n%s", name, code, f.writes, out)
		}
		if name == "print" && res.Rows[0].Password != mailImportTestPassword+"a@example.com" {
			t.Fatalf("password of the finished row is missing: %s", out)
		}
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), mailImportTestPassword+"a@example.com") { //nolint:gosec // G304: a file in the test temp folder
		t.Fatalf("file = %q %v", b, err)
	}
}

func TestMailImportPlanDetail(t *testing.T) {
	out := &mailImportOutput{}
	f := &mailImportFake{boxes: []string{"old@example.com"}}
	runMailImportText(t, f, "address,linked_user\na@example.com,user-42\nold@example.com,\n", out, "--dry-run")
	got := out.String()
	if !strings.Contains(got, "linked user set") || strings.Contains(got, "user-42") || !strings.Contains(got, "mail mailboxes passwd old@example.com") {
		t.Fatalf("plan: %s", got)
	}
}
