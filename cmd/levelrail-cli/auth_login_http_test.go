package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestOfferFirstRunLogin_PlainHTTPEndsWithNextCommands(t *testing.T) {
	setTestHome(t, t.TempDir())
	var stdout, stderr bytes.Buffer
	_, _, ok := offerFirstRunLogin("lrail", "default", "http://203.0.113.5:8080", envMap(), strings.NewReader("\n\n"), &stdout, &stderr)
	if ok {
		t.Fatal("plain http off loopback must stay refused")
	}
	for _, want := range []string{
		"refusing to send credentials over plain http",
		"lrail login https://203.0.113.5\n",
		"lrail login http://203.0.113.5:8080 --insecure-http --device   # only on a private network you trust",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr missing %q: %q", want, stderr.String())
		}
	}
}

func TestAuthLoginUsage_PlainHTTPMatchesBehaviour(t *testing.T) {
	usage := authLoginUsage("lrail")
	if strings.Contains(strings.ToLower(usage), "works over plain http") {
		t.Errorf("help still promises plain http: %q", usage)
	}
	if !strings.Contains(usage, "including --device and --code") {
		t.Errorf("help does not say device and code are refused too: %q", usage)
	}
}
