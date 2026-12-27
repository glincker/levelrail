package main

import (
	"bytes"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintCreatedAddress(t *testing.T) {
	var out bytes.Buffer
	printCreatedAddress(&out, appResource{AutoDomain: "web.example.com", DNS: &apiclient.DomainDNSResult{DNS: "error", Message: "token rejected"}})
	want := "address: https://web.example.com\ndns: error (token rejected)\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}
