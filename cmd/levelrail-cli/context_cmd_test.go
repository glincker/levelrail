package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

func ctxEnv(string) (string, bool) { return "", false }

func setupContexts(t *testing.T) {
	t.Helper()
	setTestHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, name := range []string{"prod", "stage"} {
		if err := writeCredentialsFile("lrtest", name, credentials{APIURL: "https://" + name + ".example", Token: "x", InstanceID: "abcdef1234567890", ServerName: name + "-box"}); err != nil {
			t.Fatal(err)
		}
	}
}

func protectProd(t *testing.T) {
	t.Helper()
	var out, errb bytes.Buffer
	if code := runContext("lrtest", []string{"set", "prod", "--protect"}, &out, &errb, ctxEnv); code != exitOK {
		t.Fatalf("protect: %d %s", code, errb.String())
	}
}

func fakeTerminal(t *testing.T, tty bool, input string) {
	t.Helper()
	oldTTY, oldIn, oldCI := contextGuardIsTTY, stdinSource, ciMode
	contextGuardIsTTY = func(io.Reader) bool { return tty }
	stdinSource = strings.NewReader(input)
	ciMode = !tty
	t.Cleanup(func() { contextGuardIsTTY, stdinSource, ciMode = oldTTY, oldIn, oldCI })
}

func guard(args []string, confirm string) error {
	var errb bytes.Buffer
	return guardProtectedContext("lrtest", args, confirm, func(k string) (string, bool) {
		if k == envProfile {
			return "prod", true
		}
		return "", false
	}, stdinSource, &errb)
}

func TestContext_UseSwitchesCurrent(t *testing.T) {
	setupContexts(t)
	var out, errb bytes.Buffer
	if code := runContext("lrtest", []string{"use", "stage"}, &out, &errb, ctxEnv); code != exitOK {
		t.Fatalf("use: %d %s", code, errb.String())
	}
	if readCurrentContext("lrtest") != "stage" {
		t.Fatal("current context not saved")
	}
	for _, want := range []string{"stage", "stage.example", "abcdef"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
	if code := runContext("lrtest", []string{"use", "nope"}, &out, &errb, ctxEnv); code == exitOK {
		t.Fatal("unknown context must fail")
	}
}

func TestContext_ProtectedRequiresTypedName(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	fakeTerminal(t, true, "yes\n")
	if err := guard([]string{"deploy", "web"}, ""); err == nil {
		t.Fatal("y/yes must not pass, the name must be typed")
	}
	fakeTerminal(t, true, "prod\n")
	if err := guard([]string{"deploy", "web"}, ""); err != nil {
		t.Fatalf("typed name should pass: %v", err)
	}
}

func TestContext_ProtectedRefusesInCIWithoutFlags(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	fakeTerminal(t, false, "prod\n")
	if err := guard([]string{"rm", "web"}, ""); err == nil || !strings.Contains(err.Error(), "--context-confirm prod") {
		t.Fatalf("want refusal naming the flag, got %v", err)
	}
	if err := guard([]string{"rm", "web", "--yes"}, "stage"); err == nil {
		t.Fatal("wrong context name must fail")
	}
	if err := guard([]string{"rm", "web"}, "prod"); err == nil {
		t.Fatal("--context-confirm without --yes must fail in CI")
	}
	if err := guard([]string{"rm", "web", "--yes"}, "prod"); err != nil {
		t.Fatalf("both flags should pass: %v", err)
	}
}

func TestContext_UnprotectedUnchanged(t *testing.T) {
	setupContexts(t)
	fakeTerminal(t, false, "")
	if err := guard([]string{"deploy", "web"}, ""); err != nil {
		t.Fatalf("unprotected context must not be guarded: %v", err)
	}
	protectProd(t)
	var out, errb bytes.Buffer
	fakeTerminal(t, false, "")
	if code := runContext("lrtest", []string{"unprotect", "prod"}, &out, &errb, ctxEnv); code == exitOK {
		t.Fatal("unprotect without a terminal or --yes must fail")
	}
	if code := runContext("lrtest", []string{"unprotect", "prod", "--yes"}, &out, &errb, ctxEnv); code != exitOK {
		t.Fatalf("unprotect: %d %s", code, errb.String())
	}
	if err := guard([]string{"deploy", "web"}, ""); err != nil {
		t.Fatalf("unprotected again: %v", err)
	}
	protectProd(t)
	for _, args := range [][]string{{"apps", "list"}, {"deploy", "web", "--dry-run"}, {"apps", "delete", "--help"}, {"config", "delete-context", "x"}, {"logs", "web"}} {
		if err := guard(args, ""); err != nil {
			t.Errorf("%v must not be guarded: %v", args, err)
		}
	}
}

func TestContext_ListAndShowJSON(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	var out, errb bytes.Buffer
	if code := runContext("lrtest", []string{"list", "--json"}, &out, &errb, ctxEnv); code != exitOK {
		t.Fatalf("list: %d %s", code, errb.String())
	}
	var rows []contextInfo
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("list json: %v %s", err, out.String())
	}
	protected := map[string]bool{}
	for _, r := range rows {
		protected[r.Name] = r.Protected
	}
	if !protected["prod"] || protected["stage"] {
		t.Errorf("protected flags wrong: %v", protected)
	}
	out.Reset()
	if code := runContext("lrtest", []string{"show", "prod", "--json"}, &out, &errb, ctxEnv); code != exitOK {
		t.Fatalf("show: %d %s", code, errb.String())
	}
	var info contextInfo
	if err := json.Unmarshal(out.Bytes(), &info); err != nil || info.Host != "prod.example" || info.ServerShortID == "" || !info.Protected {
		t.Fatalf("show json: %v %+v", err, info)
	}
}

func TestContext_GuardIsSingleChokePoint(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	fakeTerminal(t, false, "")
	destructive := [][]string{
		{"deploy", "web"}, {"rollback", "web"}, {"restart", "web"}, {"rm", "web"}, {"delete", "app", "web"},
		{"restore", "b1"}, {"backup", "restore", "b1"}, {"env", "set", "A=1"}, {"env", "unset", "A"}, {"env", "push"},
		{"apps", "delete", "web"}, {"apps", "deploy", "web"}, {"apps", "rollback", "web"}, {"apps", "restart", "web"},
		{"databases", "delete", "db1"}, {"tokens", "revoke", "t1"}, {"cloud", "instances", "stop", "i-1"}, {"domains", "rm", "a.example"},
		{"apps", "scale", "web"}, {"nodes", "drain", "n1"}, {"compose", "down"}, {"apps", "promote", "web"},
	}
	var missed []string
	for _, args := range destructive {
		if err := guard(args, ""); err == nil {
			missed = append(missed, strings.Join(args, " "))
		}
	}
	if len(missed) > 0 {
		t.Errorf("verbs that bypass the guard: %v", missed)
	}
	// The dispatcher calls the guard once for every verb, so a real run is refused before any handler.
	var out, errb bytes.Buffer
	code := runDispatch("lrtest", []string{"deploy", "web", "--profile", "prod"}, &out, &errb, ctxEnv)
	if code == exitOK || !strings.Contains(errb.String(), "protected") {
		t.Fatalf("dispatch must refuse: %d %s", code, errb.String())
	}
}

func guardEnv(args []string, env map[string]string) error {
	var errb bytes.Buffer
	return guardProtectedContext("lrtest", args, "", func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}, stdinSource, &errb)
}

func TestContext_GuardHonoursFlagOrderAndEnv(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	fakeTerminal(t, false, "")
	none := map[string]string{}
	cases := map[string][]string{
		"leading profile":       {"--profile", "prod", "deploy", "web"},
		"leading profile eq":    {"--profile=prod", "deploy", "web"},
		"leading context":       {"--context", "prod", "rm", "web"},
		"leading context eq":    {"--context=prod", "rm", "web"},
		"trailing profile":      {"deploy", "web", "--profile", "prod"},
		"trailing profile eq":   {"deploy", "web", "--profile=prod"},
		"unknown leading flag":  {"--frob", "list", "deploy"},
		"mixed flags one prod":  {"--profile", "stage", "deploy", "--profile", "prod"},
		"leading flag hides rm": {"--json", "rm", "web"},
	}
	for name, args := range cases {
		env := none
		if name == "leading flag hides rm" {
			env = map[string]string{envProfile: "prod"}
		}
		if name == "unknown leading flag" {
			env = map[string]string{envProfile: "prod"}
		}
		if err := guardEnv(args, env); err == nil {
			t.Errorf("%s: %v must be guarded", name, args)
		}
	}
	if err := guardEnv([]string{"deploy", "web"}, map[string]string{envProfile: "prod"}); err == nil {
		t.Error("env selected protected profile must be guarded")
	}
	if err := guardEnv([]string{"--profile", "stage", "deploy", "web"}, map[string]string{envProfile: "prod"}); err != nil {
		t.Errorf("explicit unprotected profile overrides env: %v", err)
	}
}

// readAllowed is an independent oracle for the tree walk: the spec's allow-list, written out once more.
func readAllowed(path []string) bool {
	top := map[string]bool{"list": true, "ls": true, "ps": true, "show": true, "get": true, "status": true, "logs": true, "doctor": true, "version": true, "help": true, "explain": true, "docs": true, "whoami": true, "completion": true, "prompt": true, "commands": true}
	sub := map[string]bool{"list": true, "ls": true, "get": true, "show": true, "status": true, "logs": true, "describe": true, "history": true, "search": true, "inspect": true, "tree": true, "health": true, "metrics": true, "events": true, "usage": true, "lock-status": true, "fleet": true}
	if top[path[0]] {
		return true
	}
	return len(path) > 1 && sub[path[len(path)-1]]
}

func walkLeaves(prefix []string, n *clitree.Node, out *[][]string) {
	if n == nil || len(n.Subs) == 0 {
		*out = append(*out, append([]string(nil), prefix...))
		return
	}
	for k, c := range n.Subs {
		walkLeaves(append(prefix, k), c, out)
	}
}

func TestContext_GuardCoversEveryTreeLeaf(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	fakeTerminal(t, false, "")
	var leaves [][]string
	for verb, n := range clitree.Tree {
		walkLeaves([]string{verb}, n, &leaves)
	}
	var wrong []string
	for _, p := range leaves {
		if localOnlyVerbs[p[0]] {
			continue
		}
		guarded := guard(p, "") != nil
		if guarded == readAllowed(p) {
			wrong = append(wrong, strings.Join(p, " "))
		}
	}
	if len(wrong) > 0 {
		t.Errorf("guard disagrees with the read allow-list for: %v", wrong)
	}
}

func TestContext_MutatingAndReadTables(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	fakeTerminal(t, false, "")
	for _, args := range [][]string{
		{"deploy", "web"}, {"rollback", "web"}, {"restart", "web"}, {"rm", "web"}, {"apps", "delete", "web"},
		{"backup", "restore", "b1"}, {"env", "set", "A=1"}, {"env", "unset", "A"}, {"env", "push"},
		{"domains", "clear", "web"}, {"apps", "disable", "web"}, {"db", "params", "unset", "x"},
		{"jobs", "run", "j1"}, {"jobs", "pause", "j1"}, {"auth", "2fa", "disable"}, {"frobnicate"}, {"frobnicate", "list"},
	} {
		if err := guard(args, ""); err == nil {
			t.Errorf("%v must be guarded", args)
		}
	}
	for _, args := range [][]string{
		{"list"}, {"apps", "get", "web"}, {"nodes", "list"}, {"logs", "web"}, {"doctor"}, {"version"}, {"whoami"},
		{"context", "show", "prod"}, {"prompt"},
	} {
		if err := guard(args, ""); err != nil {
			t.Errorf("%v must pass: %v", args, err)
		}
	}
}

func TestPrompt_ShowsProtectedMarker(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	var out, errb bytes.Buffer
	env := func(k string) (string, bool) {
		if k == envProfile {
			return "prod", true
		}
		return "", false
	}
	if code := runPrompt("lrtest", nil, &out, &errb, env); code != exitOK || !strings.HasPrefix(strings.TrimSpace(out.String()), "lr:prod!") {
		t.Fatalf("prompt: %d %q", code, out.String())
	}
}
