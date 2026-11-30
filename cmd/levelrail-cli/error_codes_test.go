package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func runExplainTest(args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	code := runExplain("lr", args, &out, &errb, nil)
	return out.String(), errb.String(), code
}

func TestExplain_KnownCode(t *testing.T) {
	out, _, code := runExplainTest("plan_stale")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"CODE:   plan_stale", "WHY:", "NEXT:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
	out, _, _ = runExplainTest("disk_full")
	if !strings.Contains(out, "DOCS:   ") || !strings.Contains(out, "/deploy-failures#disk_full") {
		t.Fatalf("deploy code should link its docs section: %q", out)
	}
}

func TestExplain_UnknownCodeSuggests(t *testing.T) {
	_, errOut, code := runExplainTest("plan_stal")
	if code == exitOK {
		t.Fatal("unknown code must exit non zero")
	}
	if !strings.Contains(errOut, "did you mean plan_stale") {
		t.Fatalf("no suggestion: %q", errOut)
	}
}

func TestExplain_ListAndJSON(t *testing.T) {
	out, _, code := runExplainTest()
	if code != exitOK || !strings.Contains(out, "plan_stale") || !strings.Contains(out, "disk_full") {
		t.Fatalf("list = %d %q", code, out)
	}
	out, _, code = runExplainTest("--json", "plan_stale")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v: %q", err, out)
	}
	for _, k := range []string{"code", "title", "why", "next", "docs"} {
		if _, ok := got[k]; !ok {
			t.Fatalf("json lacks %q: %v", k, got)
		}
	}
}

func TestExplain_NoNetwork(t *testing.T) {
	t.Setenv("LEVELRAIL_API_URL", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	if _, errOut, code := runExplainTest("--json", "plan_stale"); code != exitOK {
		t.Fatalf("explain needed the network: %d %q", code, errOut)
	}
}

func TestExplain_EveryRegisteredCodeHasText(t *testing.T) {
	if len(registeredErrorCodes) == 0 {
		t.Fatal("registry is empty")
	}
	for _, c := range registeredErrorCodes {
		exp, ok := lookupErrorCode("lr", c.Code)
		if !ok || strings.TrimSpace(exp.Why) == "" {
			t.Errorf("code %q has no explanation, add it to apiCodeText or the registry doc comment", c.Code)
		}
	}
	for code := range apiCodeText {
		if _, ok := lookupErrorCode("lr", code); !ok {
			t.Errorf("apiCodeText names %q which is not registered", code)
		}
	}
}

func TestErrorFormat_HintsExplainForKnownCode(t *testing.T) {
	known, _ := reportText(t, "lr", &apiError{StatusCode: 409, Message: "stale", Code: "plan_stale"})
	if !strings.HasSuffix(known, "hint:  run lr explain plan_stale for what it means\n") {
		t.Fatalf("known code must end with the explain hint: %q", known)
	}
	unknown, _ := reportText(t, "lr", &apiError{StatusCode: 409, Message: "stale", Code: "made_up_code"})
	if strings.Contains(unknown, "explain") {
		t.Fatalf("unknown code must not hint: %q", unknown)
	}
}
