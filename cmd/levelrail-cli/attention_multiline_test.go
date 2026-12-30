package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintAttentionHumanMultilineDetail(t *testing.T) {
	var out bytes.Buffer
	printAttentionHuman(&out, []attentionItem{{Kind: "deploy", Subject: "web", Detail: "pull refused\ndenied\tby registry"}})
	if !strings.Contains(out.String(), "pull refused denied by registry") {
		t.Fatalf("detail not flattened: %q", out.String())
	}
}
